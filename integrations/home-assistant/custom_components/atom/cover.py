"""Atom covers, such as blinds."""

from __future__ import annotations

from typing import Any

from homeassistant.components.cover import ATTR_POSITION, CoverEntity, CoverEntityFeature
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, number, setup_platform


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "cover":
            yield AtomCover(hub, device, c)


class AtomCover(AtomEntity, CoverEntity):
    _attr_supported_features = (
        CoverEntityFeature.OPEN | CoverEntityFeature.CLOSE | CoverEntityFeature.STOP | CoverEntityFeature.SET_POSITION
    )

    @property
    def current_cover_position(self) -> int | None:
        position = number(self.value("position"))
        return None if position is None else round(position)

    @property
    def is_closed(self) -> bool | None:
        position = self.current_cover_position
        return None if position is None else position == 0

    @property
    def is_opening(self) -> bool:
        return self.value("motion") == "opening"

    @property
    def is_closing(self) -> bool:
        return self.value("motion") == "closing"

    async def async_open_cover(self, **kwargs: Any) -> None:
        await self.call("open")

    async def async_close_cover(self, **kwargs: Any) -> None:
        await self.call("close")

    async def async_stop_cover(self, **kwargs: Any) -> None:
        await self.call("stop")

    async def async_set_cover_position(self, **kwargs: Any) -> None:
        await self.call(str(kwargs[ATTR_POSITION]))
