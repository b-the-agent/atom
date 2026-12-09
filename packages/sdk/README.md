# `@atom/sdk`

Zero-dependency TypeScript client for **Atom**, for apps that work with your devices: dashboards, control panels, data pipelines, and other services. It runs in **Node 22+**, **Bun**, and **Browsers**.

Devices themselves run the C++ firmware SDK in [`firmware/sdk`](../../firmware/sdk), built with PlatformIO. That is where OTA updates, Wi-Fi provisioning, and the device side of variables and functions live. Start from the examples in [`firmware/examples`](../../firmware/examples).

## Installation

```bash
bun add @atom/sdk
```

Zero runtime dependencies: relies on standard `fetch`, `WebSocket`, and `AbortController`, with optional `fetchImpl` and `WebSocketImpl` injection for custom runtimes or tests.

Authenticate with an app token (`atom tokens create my-app --scope fleet`), not a device token. Keep it on your server; don't ship it to browsers you don't control.

## Quick Start (Node 22+, Bun, or Browser)

```ts
import { Atom } from '@atom/sdk';

const os = new Atom({
  baseUrl: 'http://localhost:8080',
  token: process.env.ATOM_TOKEN!,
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
const { value, cached } = await os.variables.get(device.id, 'temp'); // live read, stored value if the device doesn't answer
const res = await os.functions.call(device.id, 'setRelay', 'on', {
  timeout_ms: 5000,
});

// Clean up when done
unsubscribe();
unsubPresence();
os.disconnect();
```

## Device State

`onDeviceUpdate` follows each device's variables, functions and components as they change, so an app can keep its controls in sync without polling. Read the full device first, then apply updates:

```ts
const device = await os.devices.get(id);          // device.components lists its lights, sensors, and so on
os.onDeviceUpdate((u) => {
  if (u.components) {/* a hello: the device re-announced its parts */}
  if (u.variables) {/* new values, keyed by variable */}
});
```

## System Events

The cloud's own system events use the `atom/` prefix instead of Particle's `spark/`: subscribe to `atom/status`, not `spark/status`. Atom never publishes `spark/*` events. See [docs/protocol.md](../../docs/protocol.md#events) for the full list of names.

```ts
os.subscribe('atom/status', (event) => {
  console.log(`${event.source_name} is ${event.data}`); // "online" or "offline"
});
```

## Device Control, Vitals & Ledgers

```ts
await os.devices.signal(device.id, true);          // start the identify blink
await os.devices.command(device.id, 'reset');      // reset | safe_mode | factory_reset | setup | vitals

const vitals = await os.vitals.list(device.id, { limit: 10 }); // newest first
await os.vitals.refresh(device.id);                             // ask the device for fresh vitals

await os.ledgers.create({ name: 'config', scope: 'fleet', direction: 'cloud_to_device' });
await os.ledgers.instances.set('config', 'greenhouse', { interval: 30 }, { mode: 'merge' });
const instances = await os.ledgers.instances.list('config');
```

Publishing accepts `contentType` and `ttl` (seconds). `Uint8Array` or `ArrayBuffer` data is base64-encoded, as the protocol requires for `application/octet-stream`, `image/jpeg` and `image/png`:

```ts
await os.publish('cam/snapshot', jpegBytes, { contentType: 'image/jpeg', ttl: 60 });
```

## Connector Operations

Run an operation your team saved on a connector; the cloud adds the credential and sends back the part of the answer the operation picks, cut to `maxBytes` (see [docs/protocol.md](../../docs/protocol.md#connectors)):

```ts
const res = await os.operations.invoke('ai.generate', { prompt: 'Name a cactus' }, { maxBytes: 512 });
if (res.ok) console.log(res.data, res.truncated);
else console.error(res.status, res.error); // the provider's failure; refusals (403, 404, 422, 429) throw AtomError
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
// Install even on devices that currently have updates disabled
await os.ota.deployToDevice(device.id, release.id, { force: true });

unsubOta();
```

## Error Handling

Non-2xx HTTP responses throw `AtomError` with `status`, `body`, and optional `code`:

```ts
import { AtomError } from '@atom/sdk';

try {
  await os.functions.call(deviceId, 'reboot');
} catch (err) {
  if (err instanceof AtomError && err.status === 503) {
    console.error('Device is offline');
  }
}
```

## Simulated Devices (testing only)

`connectDevice` connects a process as a device with a device token, so you can test apps and event flows without hardware. It is not a device runtime: it has no OTA updates or provisioning. Real devices should use the firmware SDK.

```ts
import { Atom } from '@atom/sdk';

const deviceClient = new Atom({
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

Variables can be getter functions (sync or async); the device evaluates them when it says hello and each time the cloud reads the variable live. Types (`bool`, `int`, `double`, `string`) are inferred from the values unless you pass `variableTypes`. The ping interval follows the server's `keepalive_s` unless you set `pingIntervalMs`.

```ts
const handle = deviceClient.connectDevice({
  variables: { temp: () => readSensor() },
  system: { platform: 'virtual', sdk: 'ts' },
  onSignal: (on) => console.log(on ? 'blinking' : 'stopped'),
  onCommand: (command) => {
    if (command === 'vitals') handle.sendVitals({ system: { uptime: process.uptime() } });
  },
});

await handle.ready();
console.log(handle.limits, handle.keepaliveSeconds);   // from the server's `connected` frame

const ack = await handle.publish('door', 'open', { ack: true }); // resolves on publish.ack, rejects on error or after 20 s
const serverTime = await handle.syncTime();                       // Unix ms

const config = handle.ledger('config');
config.onSync(({ data }) => console.log('config changed', data));
await config.get();                                   // asks for ledger.get, resolves on the next ledger.sync
await handle.ledger('readings').set({ temp: 21 }, { mode: 'merge' }); // device-to-cloud ledgers

// connector.invoke: resolves on connector.result (ok may be false), rejects after 45 s; at most 4 at once
const page = await handle.invoke('web.scrape', { url: 'https://example.com' }, { maxBytes: 1024 });

handle.keepAlive(120);
handle.goodbye('sleep', 300); // sends device.goodbye, then disconnects
```
