import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { DeviceOS } from '@diy-deviceos/sdk';

const baseUrl = process.env.DEVICEOS_URL ?? 'http://localhost:8080';
const token = process.env.DEVICEOS_TOKEN;
const port = Number(process.env.PORT ?? 3000);

if (!token) {
  console.error('Set DEVICEOS_TOKEN to a device token (atom devices create lightbulb).');
  process.exit(1);
}

const page = await readFile(new URL('./index.html', import.meta.url));
const browsers = new Set();

const light = { on: false, source: 'boot', connected: false };

function broadcast() {
  const frame = `data: ${JSON.stringify(light)}\n\n`;
  for (const res of browsers) res.write(frame);
}

function parseState(data) {
  let value = data;
  try {
    const parsed = JSON.parse(data);
    value = typeof parsed === 'object' && parsed !== null ? parsed.state : parsed;
  } catch {}

  const normalized = String(value).trim().toLowerCase();
  if (['on', '1', 'true'].includes(normalized)) return true;
  if (['off', '0', 'false'].includes(normalized)) return false;
  return null;
}

function setLight(on, source) {
  light.on = on;
  light.source = source;
  device.setVariable('state', on ? 'on' : 'off');
  device.setVariable('is_on', on);
  console.log(`light ${on ? 'ON' : 'OFF'} (${source})`);
  broadcast();
}

function setConnected(connected) {
  light.connected = connected;
  broadcast();
}

const device = new DeviceOS({ baseUrl, token }).connectDevice({
  firmwareVersion: '0.2.0',
  variables: { state: 'off', is_on: false },
  functions: {
    toggle: () => {
      setLight(!light.on, 'remote');
      return light.on ? 1 : 0;
    },
    set: (arg) => {
      const on = arg === 'toggle' ? !light.on : parseState(arg);
      if (on === null) return -1;
      setLight(on, 'remote');
      return on ? 1 : 0;
    },
  },
  onConnected: () => setConnected(true),
  onDisconnected: () => setConnected(false),
  onError: (err) => console.error('deviceos:', err.message),
});

device.subscribe('switch/state', (event) => {
  if (event.name !== 'switch/state') return;
  const on = parseState(event.data);
  if (on !== null) setLight(on, event.source_name || 'switch');
});

createServer((req, res) => {
  if (req.url === '/events') {
    res.writeHead(200, {
      'Content-Type': 'text/event-stream',
      'Cache-Control': 'no-cache',
      Connection: 'keep-alive',
    });
    res.write(`data: ${JSON.stringify(light)}\n\n`);
    browsers.add(res);
    req.on('close', () => browsers.delete(res));
    return;
  }

  if (req.url === '/') {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end(page);
    return;
  }

  res.writeHead(404).end();
}).listen(port, () => {
  console.log(`lightbulb at http://localhost:${port} (DeviceOS: ${baseUrl})`);
});

process.on('SIGINT', () => {
  device.disconnect();
  process.exit(0);
});
