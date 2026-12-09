"""Atom valves."""

from __future__ import annotations

from homeassistant.components.valve import ValveEntity, ValveEntityFeature
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, number, setup_platform


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "valve":
            yield AtomValve(hub, device, c)


class AtomValve(AtomEntity, ValveEntity):
    _attr_reports_position = True
    _attr_supported_features = (
        ValveEntityFeature.OPEN | ValveEntityFeature.CLOSE | ValveEntityFeature.STOP | ValveEntityFeature.SET_POSITION
    )

    @property
    def current_valve_position(self) -> int | None:
        position = number(self.value("position"))
        return None if position is None else round(position)

    @property
    def is_opening(self) -> bool:
        return self.value("motion") == "opening"

    @property
    def is_closing(self) -> bool:
        return self.value("motion") == "closing"

    async def async_open_valve(self) -> None:
        await self.call("open")

    async def async_close_valve(self) -> None:
        await self.call("close")

    async def async_stop_valve(self) -> None:
        await self.call("stop")

    async def async_set_valve_position(self, position: int) -> None:
        await self.call(str(position))
