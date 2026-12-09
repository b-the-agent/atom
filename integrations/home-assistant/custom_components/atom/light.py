"""Atom lights and LED strips."""

from __future__ import annotations

from typing import Any

from homeassistant.components.light import (
    ATTR_BRIGHTNESS,
    ATTR_EFFECT,
    ATTR_RGB_COLOR,
    ColorMode,
    LightEntity,
    LightEntityFeature,
)
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, number, setup_platform, truthy


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "light":
            yield AtomLight(hub, device, c)


def rgb(value: Any) -> tuple[int, int, int] | None:
    """The color state holds a packed 0xRRGGBB number, or #rrggbb."""
    if isinstance(value, str) and value.startswith("#") and len(value) == 7:
        value = int(value[1:], 16)
    if isinstance(value, bool) or not isinstance(value, int):
        return None
    return (value >> 16) & 0xFF, (value >> 8) & 0xFF, value & 0xFF


class AtomLight(AtomEntity, LightEntity):
    def __init__(self, hub, device, component) -> None:
        super().__init__(hub, device, component)
        states = component.get("states") or {}
        if "color" in states:
            mode = ColorMode.RGB
        elif "brightness" in states:
            mode = ColorMode.BRIGHTNESS
        else:
            mode = ColorMode.ONOFF
        self._attr_color_mode = mode
        self._attr_supported_color_modes = {mode}
        if "effect" in states and component.get("options"):
            self._attr_supported_features = LightEntityFeature.EFFECT
            self._attr_effect_list = list(component["options"])

    @property
    def is_on(self) -> bool | None:
        value = self.value("power")
        return None if value is None else truthy(value)

    @property
    def brightness(self) -> int | None:
        level = number(self.value("brightness"))
        return None if level is None else round(level * 255 / 100)

    @property
    def rgb_color(self) -> tuple[int, int, int] | None:
        return rgb(self.value("color"))

    @property
    def effect(self) -> str | None:
        return self.value("effect")

    async def async_turn_on(self, **kwargs: Any) -> None:
        args = []
        if ATTR_RGB_COLOR in kwargs:
            args.append("#{:02x}{:02x}{:02x}".format(*kwargs[ATTR_RGB_COLOR]))
        if ATTR_BRIGHTNESS in kwargs:
            args.append(f"{max(1, round(kwargs[ATTR_BRIGHTNESS] * 100 / 255))}%")
        if ATTR_EFFECT in kwargs:
            args.append(kwargs[ATTR_EFFECT])
        # A color or a level turns the light on by itself.
        for arg in args or ["on"]:
            await self.call(arg)

    async def async_turn_off(self, **kwargs: Any) -> None:
        await self.call("off")
