# ESP32 CYD Light Switch (`esp32-cyd-switch`)

A full-screen tap-on / tap-off Light Switch firmware for the **ESP32-2432S028R (Cheap Yellow Display)** connected to **Atom** with touchscreen control, remote functions, Event Bus integration, and OTA updates.

## Features

- **Full-Screen Touch UI (320×240 landscape)**:
  - **ON**: Warm amber/gold screen with glowing card, `"LIGHT ON"` / `"TAP TO TURN OFF"`.
  - **OFF**: Deep charcoal screen with outlined dark card, `"LIGHT OFF"` / `"TAP TO TURN ON"`.
  - **Cloud Status Dot**: Corner indicator (green = connected, amber = Wi-Fi connected, blue = setup portal active, red = offline).
  - **On-Screen OTA Progress Bar**: Displays version, status, and percentage while flashing an OTA update.
- **Tap-to-Toggle**: Tap anywhere on the XPT2046 resistive touchscreen or short-press the `BOOT` button (GPIO 0), both debounced by the SDK's `Button`.
- **Wi-Fi Setup Portal**: Hold `BOOT` for 3 seconds to launch the captive portal.
- **Cloud Variables**: `state` (`"on"` / `"off"`), `is_on` (`bool`), `rssi`, `uptime_s`.
- **Remote Functions**:
  - `toggle` — toggles the switch and returns `1` (ON) or `0` (OFF).
  - `set` — accepts `"on"`/`"1"`/`"true"`, `"off"`/`"0"`/`"false"`, `"toggle"`, or JSON `{"state":"on"}`; anything else returns an error.
  - `reboot` — reboots the device.
- **Event Bus**:
  - Publishes `switch/state` with `{"state":"on"|"off","source":"touch"|"button"|"remote"|"event"|"boot"}`.
  - Subscribes to `switch/set` (plain `"on"`/`"off"`/`"toggle"` or JSON `{"state":"on"}`).

## Hardware Pins (ESP32-2432S028R)

| Peripheral | Pins |
| --- | --- |
| TFT (ILI9341 on HSPI) | MISO 12, MOSI 13, SCLK 14, CS 15, DC 2, BL 21 |
| Touch (XPT2046 on VSPI) | CLK 25, MISO 39, MOSI 32, CS 33, IRQ 36 |
| Onboard RGB LED (active-LOW), the Atom status LED | R 4, G 16, B 17 |
| BOOT Button | GPIO 0 |

## Build & Flash

```bash
cd firmware/examples/esp32-cyd-switch
pio run
```

### Flash over OTA

```bash
atom ota upload .pio/build/esp32dev/firmware.bin --version 0.3.0 --platform esp32-cyd
atom ota flash <device-id> <release-id> --watch
```

### Flash over USB

```bash
pio run -t upload
```
