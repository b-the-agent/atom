"""Atom buzzers."""

from __future__ import annotations

from typing import Any

from homeassistant.components.siren import ATTR_TONE, SirenEntity, SirenEntityFeature
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, setup_platform, truthy


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "buzzer":
            yield AtomBuzzer(hub, device, c)


class AtomBuzzer(AtomEntity, SirenEntity):
    _attr_supported_features = SirenEntityFeature.TURN_ON | SirenEntityFeature.TURN_OFF | SirenEntityFeature.TONES

    def __init__(self, hub, device, component) -> None:
        super().__init__(hub, device, component)
        self._attr_available_tones = [t for t in component.get("options") or ["beep"] if t != "off"]

    @property
    def is_on(self) -> bool | None:
        value = self.value("sounding")
        return None if value is None else truthy(value)

    async def async_turn_on(self, **kwargs: Any) -> None:
        await self.call(kwargs.get(ATTR_TONE) or self._attr_available_tones[0])

    async def async_turn_off(self, **kwargs: Any) -> None:
        await self.call("off")
