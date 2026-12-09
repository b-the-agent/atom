# ESP32 CYD screen

The Cheap Yellow Display (`ESP32-2432S028R`) as a touchscreen that Atom and AI agents can drive. The sketch carries its own UI spec with two tabs:

- **Home** shows the light sensor and uptime, and controls the lamp (the onboard RGB LED) with a toggle and a brightness slider. These run on the device, so they work offline.
- **Agent** is a `generative` region. An agent connected to Atom over MCP fills it while you use it: every tap inside it reaches the agent as a UI event, and the agent answers with a patch.

Atom stores the spec the device reports, so the console's Screen tab and agents see and preview exactly what is on the display, and can replace or patch any part of it. See [docs/ui.md](../../../docs/ui.md) for the spec format.

## Build and flash

```sh
pio run -t upload
```

Configure Wi-Fi and the device token over serial (115200 baud) or the `Atom-Setup-XXXX` portal:

```text
wifi set <ssid> <password>
cloud set https://atom.raygen.dev <device-token>
```

If taps land off target, read raw touch values with `display.raw()` and pass a `TouchCalibration` to `CydDisplay`.
