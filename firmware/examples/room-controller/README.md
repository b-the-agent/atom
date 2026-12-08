# Room controller (`room-controller`)

A room controller built only from the SDK's components and reactive states, to show what each one does. It builds for an ESP32 dev board and an ESP8266 NodeMCU; pins that have nothing wired to them do no harm.

| Part | Pins (ESP32 / ESP8266) | In Atom |
| --- | --- | --- |
| `Light lamp`, dimmable, mirrors the CYD switch's `switch/state` | 25 / 12 | `lamp`, `lamp.brightness`, `lamp.color`; function `lamp` |
| `Fan fan`, speed follows the temperature from 24 to 30 °C | 26 / 13 | `fan`, `fan.speed`; function `fan` |
| `Sensor<float> temperature`, a TMP36, charted on the Telemetry tab | 34 / A0 | `temperature` |
| `Thermostat thermostat`, switches the heater relay | 27 / 14 | `thermostat`, `.temperature`, `.target`, `.mode`; function `thermostat` |
| `Cover blinds` on two relays, 18 s end to end | 32, 33 / 4, 5 | `blinds`, `blinds.motion`; function `blinds` |
| `Button wall-button`: click toggles the lamp, double click moves the blinds, hold opens the setup portal | 0 / 0 | events `wall-button/gesture` |
| `State<bool> away`, writable and saved; lowers the thermostat to 16 °C | | `away`; function `away` |
| `State<int> occupancy` from `door/count` events, republished as `room/occupancy` | | `occupancy` |

It also registers `lights-out` (a typed `bool` function) and reacts to `room/scene` events such as `{"name":"movie"}`.

```bash
cd firmware/examples/room-controller
pio run -e esp32dev -t upload     # or -e nodemcuv2
atom call room-controller lamp "40% warm"
atom call room-controller thermostat "heat 21.5"
atom call room-controller blinds 30
```
