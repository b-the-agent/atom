"""What every Atom entity shares: one component of one device."""

from __future__ import annotations

from collections.abc import Callable, Iterable
from typing import Any

from homeassistant.core import HomeAssistant, callback
from homeassistant.helpers import entity_registry as er
from homeassistant.helpers.dispatcher import async_dispatcher_connect
from homeassistant.helpers.entity import Entity
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .hub import AtomHub, device_info

Build = Callable[[AtomHub, dict[str, Any]], Iterable["AtomEntity"]]


def label(name: str) -> str:
    return name.replace("_", " ").replace(".", " ").replace("-", " ").strip().capitalize()


def truthy(value: Any) -> bool:
    return value is True or value == 1 or value in ("on", "true")


def number(value: Any) -> float | None:
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        return None
    return float(value)


def kind(component: dict[str, Any]) -> str:
    """A plain state's kind: bool, int, float, text, or choice when it has options."""
    if component.get("options"):
        return "choice"
    return (component.get("attrs") or {}).get("kind", "text")


async def setup_platform(
    hass: HomeAssistant, hub: AtomHub, async_add_entities: AddEntitiesCallback, build: Build
) -> None:
    """Add entities for every device now, and for each device Atom adds or changes later."""

    @callback
    def add(device: dict[str, Any]) -> None:
        new = [e for e in build(hub, device) if e.unique_id not in hub.entity_ids]
        hub.entity_ids.update(e.unique_id for e in new)
        if new:
            async_add_entities(new)

    for device in list(hub.devices.values()):
        add(device)
    hub.entry.async_on_unload(async_dispatcher_connect(hass, hub.signal_device, add))


class AtomEntity(Entity):
    _attr_has_entity_name = True
    _attr_should_poll = False

    def __init__(self, hub: AtomHub, device: dict[str, Any], component: dict[str, Any], role: str = "") -> None:
        self.hub = hub
        self.device_id = device["id"]
        self.component = component
        self._attr_unique_id = f"{device['uid']}-{component['type']}-{component['name']}" + (f"-{role}" if role else "")
        self._attr_name = label(component["name"]) + (f" {label(role)}" if role else "")
        self._attr_device_info = device_info(device)

    @property
    def device(self) -> dict[str, Any] | None:
        return self.hub.devices.get(self.device_id)

    @property
    def available(self) -> bool:
        device = self.device
        return self.hub.connected and device is not None and bool(device.get("online"))

    def value(self, role: str) -> Any:
        device = self.device
        variable = (self.component.get("states") or {}).get(role)
        if device is None or variable is None:
            return None
        return (device.get("variables") or {}).get(variable)

    def attr(self, name: str, default: Any = None) -> Any:
        return (self.component.get("attrs") or {}).get(name, default)

    async def call(self, arg: str) -> None:
        await self.hub.call(self.device_id, self.component["function"], arg)

    async def async_added_to_hass(self) -> None:
        self.async_on_remove(self.hub.listen(self.device_id, self._updated))

    async def async_will_remove_from_hass(self) -> None:
        self.hub.entity_ids.discard(self.unique_id)

    @callback
    def _updated(self) -> None:
        device = self.device
        if device is not None:
            current = next(
                (
                    c
                    for c in device.get("components") or []
                    if c["name"] == self.component["name"] and c["type"] == self.component["type"]
                ),
                None,
            )
            if current is None:
                # The firmware no longer has this component.
                er.async_get(self.hass).async_remove(self.entity_id)
                return
            self.component = current
        self.async_write_ha_state()
