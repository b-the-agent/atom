# Atom for Home Assistant

This custom integration brings one Atom fleet's devices into Home Assistant and keeps them in sync. When you add a device to the fleet in Atom, or approve one out of quarantine, it appears in Home Assistant with its entities, the way a newly discovered device does. Renaming the device or flashing firmware with different components updates it, and removing it or moving it to another fleet removes it.

Each component a device announces in `device.hello` becomes an entity:

| Atom component | Home Assistant entity |
| --- | --- |
| `switch`, writable `bool` state | switch |
| `light` (and LED strips, with effects) | light |
| `fan` | fan |
| `cover`, `valve` | cover, valve |
| `thermostat` | climate |
| `sensor`, `battery`, `counter` | sensor |
| `binary_sensor`, battery low and charging | binary sensor |
| `servo`, writable number state | number |
| writable `Choice` | select |
| writable text state | text |
| `buzzer` | siren |

State changes arrive over Atom's WebSocket as they happen. Controls call the component's function, as the Atom console does.

## Install

1. Copy `custom_components/atom` into your Home Assistant `config/custom_components/` folder and restart.
2. Open **Settings → Devices & services → Add integration → Atom**, and enter your Atom server (`https://atom.raygen.dev` by default).
3. Atom opens to sign in. Pick the fleet Home Assistant may see, and allow it.

Home Assistant registers itself with Atom as an OAuth client and asks for `devices:read devices:control`, so it can't change firmware, fleets, or the team. Atom's sign-in redirects through My Home Assistant, which `default_config:` includes. Revoking the token in Atom's settings asks Home Assistant to sign in again.

## Develop

```sh
uv venv -p 3.14 .venv && uv pip install -p .venv pytest-homeassistant-custom-component
.venv/bin/python -m pytest
```
