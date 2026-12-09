"""Atom choices, such as a mode."""

from __future__ import annotations

from homeassistant.components.select import SelectEntity
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, kind, setup_platform


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "state" and c.get("function") and kind(c) == "choice":
            yield AtomSelect(hub, device, c)


class AtomSelect(AtomEntity, SelectEntity):
    @property
    def options(self) -> list[str]:
        return list(self.component.get("options") or [])

    @property
    def current_option(self) -> str | None:
        value = self.value("value")
        return value if value in self.options else None

    async def async_select_option(self, option: str) -> None:
        await self.call(option)
