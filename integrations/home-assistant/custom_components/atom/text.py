"""Atom writable text states."""

from __future__ import annotations

from homeassistant.components.text import TextEntity
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, kind, setup_platform


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "state" and c.get("function") and kind(c) == "text":
            yield AtomText(hub, device, c)


class AtomText(AtomEntity, TextEntity):
    _attr_native_max = 1024

    @property
    def native_value(self) -> str | None:
        value = self.value("value")
        return None if value is None else str(value)

    async def async_set_value(self, value: str) -> None:
        await self.call(value)
