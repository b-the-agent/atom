# ESP32 CYD (ESP32-2432S028R) — DeviceOS Example

Ready-to-flash PlatformIO project demonstrating the **DeviceOS C++ Firmware Super SDK** on the Cheap Yellow Display (`ESP32-2432S028R`).

## Hardware Features

| Feature | Pin | Behavior |
|---|---|---|
| Onboard RGB LED (Active-LOW) | R=GPIO4, G=GPIO16, B=GPIO17 | Controlled via remote function `rgb` (`red`, `green`, `blue`, `cyan`, `yellow`, `magenta`, `white`, `off`, or `r,g,b`), `blink`, or event `cyd/led` |
| Onboard LDR Light Sensor | GPIO34 | Exposed as live cloud variable `light` |
| BOOT Button | GPIO0 | Short-press publishes `cyd/button`; 3-second long-press launches the Wi-Fi Captive Setup Portal |

## Exposed Variables & Functions

- **Variables**: `light`, `led_state`, `rssi`, `free_heap`, `uptime_s`
- **Functions**: `rgb`, `blink`, `reboot`
- **Subscribed Events**: `cyd/` (`cyd/led` updates LED color)
- **Published Events**: `cyd/online`, `cyd/button`, `cyd/telemetry`

## Build & Configure

```bash
pio run
```

To configure credentials over Serial (115200 baud) or via the `DeviceOS-Setup-XXXX` captive portal (`http://192.168.4.1`):

```text
wifi set <ssid> <password>
cloud set http://<your-host>:8000 <device-token>
status
```
