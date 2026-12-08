import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { DeviceOS } from '@diy-deviceos/sdk';

const baseUrl = process.env.ATOM_URL ?? 'http://localhost:8080';
const token = process.env.ATOM_TOKEN;
const switchName = process.env.SWITCH_DEVICE ?? 'cyd-switch';
const port = Number(process.env.PORT ?? 3000);

if (!token) {
    console.error('Set ATOM_TOKEN to an app token (atom tokens create web-lightbulb --scope fleet).');
    process.exit(1);
}

const atom = new DeviceOS({ baseUrl, token });
const devices = await atom.devices.list();
const lightSwitch = devices.find((d) => d.name === switchName || d.uid === switchName);

if (!lightSwitch) {
    console.error(`No device named "${switchName}". Set SWITCH_DEVICE to your switch's name or UID.`);
    process.exit(1);
}

const page = await readFile(new URL('./index.html', import.meta.url));
const browsers = new Set();
const light = { on: false, source: 'boot', connected: lightSwitch.online };

function broadcast() {
    const frame = `data: ${JSON.stringify(light)}\n\n`;
    for (const res of browsers) res.write(frame);
}

function parseState(data) {
    try {
        const parsed = JSON.parse(data);
        return typeof parsed === 'object' && parsed !== null ? parsed.state : parsed;
    } catch {
        return data;
    }
}

function setLight(state, source) {
    if (state !== 'on' && state !== 'off') return;
    light.on = state === 'on';
    light.source = source;
    broadcast();
}

const variables = await atom.variables.getAll(lightSwitch.id);
setLight(variables.state, lightSwitch.name);

atom.subscribe(
    'switch/state',
    (event) => {
        if (event.source_device_id !== lightSwitch.id) return;
        setLight(parseState(event.data), event.source_name || lightSwitch.name);
    },
    { fleet: lightSwitch.fleet },
);

atom.onPresence((presence) => {
    if (presence.device_id !== lightSwitch.id) return;
    light.connected = presence.online;
    broadcast();
});

createServer(async (req, res) => {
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

    if (req.url === '/toggle' && req.method === 'POST') {
        try {
            await atom.functions.call(lightSwitch.id, 'toggle', '', { timeout_ms: 5000 });
            res.writeHead(204).end();
        } catch (err) {
            res.writeHead(502, { 'Content-Type': 'text/plain' }).end(err.message);
        }
        return;
    }

    if (req.url === '/') {
        res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
        res.end(page);
        return;
    }

    res.writeHead(404).end();
}).listen(port, () => {
    console.log(`web-lightbulb at http://localhost:${port}, controlling ${lightSwitch.name} on ${baseUrl}`);
});

process.on('SIGINT', () => {
    atom.disconnect();
    process.exit(0);
});
