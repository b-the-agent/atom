"""Atom servos, and writable numeric states."""

from __future__ import annotations

from homeassistant.components.number import NumberEntity, NumberMode
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, kind, number, setup_platform


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "servo":
            yield AtomNumber(hub, device, c, "angle")
        elif c["type"] == "state" and c.get("function") and kind(c) in ("int", "float"):
            yield AtomNumber(hub, device, c, "value")


class AtomNumber(AtomEntity, NumberEntity):
    def __init__(self, hub, device, component, state: str) -> None:
        super().__init__(hub, device, component)
        self._state = state
        low, high = number(self.attr("min")), number(self.attr("max"))
        self._integer = component["type"] == "servo" or kind(component) == "int"
        if low is None or high is None:
            # Without a range the console shows a text box, so Home Assistant does too.
            self._attr_mode = NumberMode.BOX
            low, high = -1e9, 1e9
        else:
            self._attr_mode = NumberMode.SLIDER
        self._attr_native_min_value = low
        self._attr_native_max_value = high
        self._attr_native_step = number(self.attr("step")) or (1 if self._integer else (high - low) / 100)
        self._attr_native_unit_of_measurement = self.attr("unit")

    @property
    def native_value(self) -> float | None:
        return number(self.value(self._state))

    async def async_set_native_value(self, value: float) -> None:
        await self.call(str(round(value)) if self._integer else f"{value:g}")
