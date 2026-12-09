# ESP32 CYD for agents

The Cheap Yellow Display (`ESP32-2432S028R`) with no UI of its own. The whole screen is one `generative` region, so agents connected to Atom over MCP draw everything on it and hear every tap. Until one does, it says it is waiting for an agent.

What agents can use:

| What | How |
| --- | --- |
| The screen | `get_ui_catalog`, then `set_device_screen` with `pin: true` so the screen survives reboots, `patch_device_screen` for changes, `preview_device_screen` to see it |
| Taps | `wait_for_screen_events`, answering each with a patch (the region shows a spinner until then) |
| Screen brightness | `theme.brightness` (0 to 255) in the spec |
| RGB LED | the `lamp` light: function `lamp` with `on`, `off`, `toggle`, `40%`, `#ff8800` or `red`; its states are `lamp`, `lamp.brightness` and `lamp.color` |
| Light sensor | the `light` variable, 0 (dark) to 4095 |
| Speaker | function `beep` with `[hz] [ms]`, 2000 Hz for 100 ms by default |

An update downloaded over the air installs once nobody has touched the screen for five minutes.

## Build and flash

```sh
pio run -t upload
```

Configure Wi-Fi and the device token over serial (115200 baud) or the `Atom-Setup-XXXX` portal:

```text
wifi set <ssid> <password>
cloud set https://atom.raygen.dev <device-token>
```
