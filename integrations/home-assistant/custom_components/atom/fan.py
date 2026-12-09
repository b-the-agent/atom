"""Atom fans."""

from __future__ import annotations

from typing import Any

from homeassistant.components.fan import FanEntity, FanEntityFeature
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, number, setup_platform, truthy


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "fan":
            yield AtomFan(hub, device, c)


class AtomFan(AtomEntity, FanEntity):
    _attr_supported_features = FanEntityFeature.SET_SPEED | FanEntityFeature.TURN_ON | FanEntityFeature.TURN_OFF

    def __init__(self, hub, device, component) -> None:
        super().__init__(hub, device, component)
        if component.get("options"):
            self._attr_supported_features |= FanEntityFeature.PRESET_MODE
            self._attr_preset_modes = list(component["options"])

    @property
    def is_on(self) -> bool | None:
        value = self.value("power")
        return None if value is None else truthy(value)

    @property
    def percentage(self) -> int | None:
        speed = number(self.value("speed"))
        if speed is None:
            return None
        return round(speed) if self.is_on else 0

    async def async_set_percentage(self, percentage: int) -> None:
        await self.call(f"{percentage}%" if percentage else "off")

    async def async_set_preset_mode(self, preset_mode: str) -> None:
        await self.call(preset_mode)

    async def async_turn_on(self, percentage: int | None = None, preset_mode: str | None = None, **kwargs: Any) -> None:
        if preset_mode:
            await self.call(preset_mode)
        elif percentage is not None:
            await self.async_set_percentage(percentage)
        else:
            await self.call("on")

    async def async_turn_off(self, **kwargs: Any) -> None:
        await self.call("off")
