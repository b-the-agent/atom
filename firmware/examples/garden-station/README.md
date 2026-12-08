# Garden station (`garden-station`)

A garden station that uses the SDK's inputs, outputs, timers and triggers together. It builds for an ESP32 dev board and an ESP8266 NodeMCU; pins with nothing wired to them do no harm. Atom's device page shows a control for each part.

| Part | Pins (ESP32 / ESP8266) | In Atom |
| --- | --- | --- |
| `Sensor<int> soil`, a capacitive probe, calibrated, median-filtered and smoothed | 34 / A0 | `soil` (%) |
| `Counter rain`, a tipping-bucket gauge at 0.2794 mm a tip, saved across reboots | 27 / 14 | `rain` (mm), `rain.rate` (mm/h); function `rain reset` |
| `BinarySensor shed-door`, a reed switch, published as `garden/shed-door` | 14 / 12 | `shed-door` |
| `Battery battery` on a 1:2 divider (ESP32 only) | 35 | `battery`, `.voltage`, `.low` |
| `Valve water` on two relays, 6 s to open | 25, 26 / 13, 15 | `water`, `water.motion`; function `water` |
| `ServoMotor vent`, 0 to 90° at 30° a second | 18 / 4 | `vent`; function `vent` |
| `Buzzer buzzer`, a passive piezo | 19 / 5 | `buzzer`; function `buzzer` |
| `LedStrip lights`, 30 WS2812 pixels with effects | 5 / 2 | `lights`, `.brightness`, `.color`, `.effect`; function `lights` |
| `Encoder dial`, sets the strip's brightness 5 % a detent | 32, 33 / 0, 16 | none |
| `Choice watering` (off, auto, manual) and `State<int> dry-below` (5 to 80), writable and saved | | `watering`, `dry-below` |
| `State<bool> needs-water`, derived from the soil and `dry-below` | | `needs-water` |

What it does on its own:

- Once the soil has been dry for 10 minutes and watering is `auto`, it opens the valve for 5 minutes unless it is raining. The `dry-soil` trigger shows in Atom while that condition holds.
- If the shed door stays open for 5 minutes, it beeps twice and pulses the strip red, and goes back to a solid strip when the door closes.
- It publishes `garden/battery-critical` when the battery drops below 10 %, a `garden/report` every 15 minutes, and `garden/vent` 2 seconds after the vent stops moving.

```bash
cd firmware/examples/garden-station
pio run -e esp32dev -t upload     # or -e nodemcuv2
atom call garden-station water open
atom call garden-station vent +15
atom call garden-station lights "rainbow 40%"
atom call garden-station watering manual
```
