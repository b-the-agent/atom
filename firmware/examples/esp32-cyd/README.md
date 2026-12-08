# ESP32 CYD (ESP32-2432S028R) — DeviceOS Example

Ready-to-flash PlatformIO project demonstrating the **DeviceOS C++ Firmware Super SDK** on the Cheap Yellow Display (`ESP32-2432S028R`).

## Hardware Features

| Feature | Pin | Behavior |
|---|---|---|
| 2.8" ILI9341 TFT Display (320×240) | HSPI (MISO=12, MOSI=13, SCLK=14, CS=15, DC=2, BL=21) | Full-screen RGB fill via remote function `rgb` or events `cyd/rgb` / `cyd/led` |
| Onboard RGB LED (Active-LOW) | R=GPIO4, G=GPIO16, B=GPIO17 | Stays in sync with the TFT display color; blinks via `blink` |
| Onboard LDR Light Sensor | GPIO34 | Exposed as live cloud variable `light` |
| BOOT Button | GPIO0 | Short-press publishes `cyd/button`; 3-second long-press launches the Wi-Fi Captive Setup Portal |

## `rgb` Color Formats

The `rgb` remote function (and `cyd/rgb` / `cyd/led` events) accepts:

- **Named colors**: `red`, `green`, `blue`, `cyan`, `magenta`, `yellow`, `white`, `orange`, `purple`, `pink`, `off`, `black`
- **Hex colors**: `#rrggbb` or `rrggbb` (e.g. `#22d3ee`, `ff6600`)
- **Comma-separated RGB**: `r,g,b` in `0–255` (e.g. `255,128,0`); binary `0`/`1` triples like `1,0,1` automatically scale `1` to `255`

## Exposed Variables & Functions

- **Variables**: `light`, `led_state`, `display_color`, `rssi`, `free_heap`, `uptime_s`
- **Functions**: `rgb`, `blink`, `reboot`
- **Subscribed Events**: `cyd/` (`cyd/led` and `cyd/rgb` update the TFT display and LED color)
- **Published Events**: `cyd/online`, `cyd/button`, `cyd/telemetry`

## Build & Configure

```bash
pio run
```

To configure credentials over Serial (115200 baud) or via the `DeviceOS-Setup-XXXX` captive portal (`http://192.168.4.1`):

```text
wifi set <ssid> <password>
cloud set https://atom.raygen.dev <device-token>
status
```
