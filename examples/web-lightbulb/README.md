# Web Lightbulb

A small web app that controls a device through the TypeScript SDK. It shows a bulb that follows the `esp32-cyd-switch` firmware's `switch/state` events live, and clicking the bulb calls the switch's `toggle` function. The app token stays on the server.

The app is not a device itself. The switch runs [PlatformIO firmware](../../firmware/examples/esp32-cyd-switch); for a second device that mirrors it, flash [`esp8266-switch-led`](../../firmware/examples/esp8266-switch-led).

## Run

```bash
atom tokens create web-lightbulb --scope fleet   # copy the app token
cd examples/web-lightbulb
npm install
ATOM_URL=http://localhost:8080 ATOM_TOKEN=<app-token> SWITCH_DEVICE=cyd-switch npm start
# open http://localhost:3000
```

`SWITCH_DEVICE` is the switch's name or UID. `npm start` also reads these variables from a local `.env` file if present.
