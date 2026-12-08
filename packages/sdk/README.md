# `@diy-deviceos/sdk`

Zero-dependency TypeScript SDK for **DIY DeviceOS** — works identically in **Node 22+**, **Bun**, and **Browsers**.

## Installation

```bash
bun add @diy-deviceos/sdk
```

Zero runtime dependencies: relies on standard `fetch`, `WebSocket`, and `AbortController`, with optional `fetchImpl` and `WebSocketImpl` injection for custom runtimes or tests.

## Quick Start (Node 22+, Bun, or Browser)

```ts
import { DeviceOS } from '@diy-deviceos/sdk';

const os = new DeviceOS({
  baseUrl: 'http://localhost:8080',
  token: process.env.DEVICEOS_TOKEN!,
});

// 1. Register a device (returns a device-scoped token)
const { device, token: deviceToken } = await os.devices.create({
  name: 'greenhouse-sensor-01',
  fleet: 'greenhouse',
  platform: 'esp32',
  firmware_version: '1.2.0',
});

// 2. Publish an event (objects are automatically JSON-stringified)
await os.publish('temp/greenhouse', { celsius: 23.4, humidity: 61 }, {
  fleet: 'greenhouse',
});

// 3. Subscribe to the global Event Bus over auto-reconnecting WebSocket
const unsubscribe = os.subscribe('temp/', (event) => {
  console.log(event.name, JSON.parse(event.data));
}, { fleet: 'greenhouse' });

// 4. Listen for device online/offline presence changes
const unsubPresence = os.onPresence((p) => {
  console.log(`Device ${p.uid} is now ${p.online ? 'online' : 'offline'}`);
});

// 5. Read/write variables & invoke remote functions
await os.variables.set(device.id, 'target_temp', 22.5);
const vars = await os.variables.getAll(device.id);
const res = await os.functions.call(device.id, 'setRelay', 'on', {
  timeout_ms: 5000,
});

// Clean up when done
unsubscribe();
unsubPresence();
os.disconnect();
```

## Streaming Events via SSE (Fetch-based)

`streamSSE` uses standard `fetch` streaming with `Authorization: Bearer` headers — no `EventSource` polyfills required in Node, Bun, or Browsers:

```ts
const stream = os.streamSSE('temp/', (event) => {
  console.log('SSE event:', event.name, event.data);
}, { fleet: 'greenhouse' });

// Stop streaming later:
stream.close();
```

## Virtual Device Mode (Edge Scripts / Vercel Boards / Simulators)

Connect any Node/Bun process or web app as a first-class DeviceOS device with live variables, remote functions, and pub/sub:

```ts
import { DeviceOS } from '@diy-deviceos/sdk';

const deviceClient = new DeviceOS({
  baseUrl: 'http://localhost:8080',
  token: deviceToken,
});

const handle = deviceClient.connectDevice({
  firmwareVersion: '1.0.0',
  variables: {
    status: 'idle',
    uptimeSec: 0,
  },
  functions: {
    setMode: async (arg) => {
      handle.setVariable('status', arg);
      handle.publish('board/mode-changed', { mode: arg });
      return 1;
    },
    ping: () => 'pong',
  },
});

await handle.ready();

// Update variables or publish telemetry over the device WebSocket
handle.setVariable('uptimeSec', 42);
handle.publish('telemetry/heartbeat', { ok: true });

// Subscribe to commands from the fleet
const unsub = handle.subscribe('cmd/', (event) => {
  console.log('Command received:', event.name, event.data);
});

// Clean shutdown
unsub();
handle.disconnect();
```

## Firmware Releases & OTA Updates

```ts
// Upload a firmware binary
const release = await os.releases.upload({
  file: await Bun.file('firmware.bin').bytes(),
  filename: 'cyd-1.2.0.bin',
  version: '1.2.0',
  platform: 'esp32-cyd',
  fleet: 'greenhouse',
  notes: 'Added TFT RGB support',
});

// Watch live OTA progress over WebSocket
const unsubOta = os.onOtaStatus((ev) => {
  console.log(`Deployment #${ev.deployment_id}: ${ev.status} (${ev.progress}%)`);
});

// Deploy to a single device or roll out to a fleet
await os.ota.deployToDevice(device.id, release.id);
await os.ota.deployToFleet('greenhouse', release.id, { online_only: true });

unsubOta();
```

## Error Handling

Non-2xx HTTP responses throw `DeviceOSError` with `status`, `body`, and optional `code`:

```ts
import { DeviceOSError } from '@diy-deviceos/sdk';

try {
  await os.functions.call(deviceId, 'reboot');
} catch (err) {
  if (err instanceof DeviceOSError && err.status === 503) {
    console.error('Device is offline');
  }
}
```
