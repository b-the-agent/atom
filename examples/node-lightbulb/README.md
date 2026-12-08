# Node Lightbulb

A tiny virtual lightbulb. It connects to DIY DeviceOS as a device, subscribes to `switch/state` (e.g. from the `esp32-cyd-switch` firmware), and serves a little web page at `http://localhost:3000` with a bulb that lights up live (Server-Sent Events). The device token stays on the server.

It also exposes:

- **Variables**: `state` (`"on"` / `"off"`), `is_on` (`bool`)
- **Functions**: `toggle`, `set` (`on` / `off` / `toggle`)

## Run

```bash
atom devices create lightbulb      # copy the device token
cd examples/node-lightbulb
npm install
DEVICEOS_URL=http://localhost:8080 DEVICEOS_TOKEN=<device-token> npm start
# open http://localhost:3000
```

`npm start` also reads `DEVICEOS_URL` / `DEVICEOS_TOKEN` from a local `.env` file if present.

Flip the switch, or:

```bash
atom call lightbulb toggle
```
