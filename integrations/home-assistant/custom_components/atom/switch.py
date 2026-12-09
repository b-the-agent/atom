"""Atom switches, and writable on/off states."""

from __future__ import annotations

from typing import Any

from homeassistant.components.switch import SwitchEntity
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, kind, setup_platform, truthy


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "switch":
            yield AtomSwitch(hub, device, c, "power", "on", "off")
        elif c["type"] == "state" and c.get("function") and kind(c) == "bool":
            yield AtomSwitch(hub, device, c, "value", "true", "false")


class AtomSwitch(AtomEntity, SwitchEntity):
    def __init__(self, hub, device, component, state: str, on: str, off: str) -> None:
        super().__init__(hub, device, component)
        self._state, self._on, self._off = state, on, off

    @property
    def is_on(self) -> bool | None:
        value = self.value(self._state)
        return None if value is None else truthy(value)

    async def async_turn_on(self, **kwargs: Any) -> None:
        await self.call(self._on)

    async def async_turn_off(self, **kwargs: Any) -> None:
        await self.call(self._off)
