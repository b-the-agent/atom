"""Atom thermostats."""

from __future__ import annotations

from typing import Any

from homeassistant.components.climate import (
    ATTR_TEMPERATURE,
    ClimateEntity,
    ClimateEntityFeature,
    HVACAction,
    HVACMode,
)
from homeassistant.const import UnitOfTemperature
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, number, setup_platform

MODES = {"off": HVACMode.OFF, "heat": HVACMode.HEAT, "cool": HVACMode.COOL, "auto": HVACMode.AUTO}
ACTIONS = {"idle": HVACAction.IDLE, "heating": HVACAction.HEATING, "cooling": HVACAction.COOLING, "off": HVACAction.OFF}


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        if c["type"] == "thermostat":
            yield AtomThermostat(hub, device, c)


class AtomThermostat(AtomEntity, ClimateEntity):
    _attr_temperature_unit = UnitOfTemperature.CELSIUS
    _attr_supported_features = (
        ClimateEntityFeature.TARGET_TEMPERATURE | ClimateEntityFeature.TURN_ON | ClimateEntityFeature.TURN_OFF
    )

    def __init__(self, hub, device, component) -> None:
        super().__init__(hub, device, component)
        self._attr_hvac_modes = [MODES[m] for m in component.get("options") or MODES if m in MODES]
        self._attr_target_temperature_step = number(self.attr("step")) or 0.5

    @property
    def hvac_mode(self) -> HVACMode | None:
        return MODES.get(self.value("mode"))

    @property
    def hvac_action(self) -> HVACAction | None:
        return ACTIONS.get(self.value("action"))

    @property
    def current_temperature(self) -> float | None:
        return number(self.value("temperature"))

    @property
    def target_temperature(self) -> float | None:
        return number(self.value("target"))

    async def async_set_temperature(self, **kwargs: Any) -> None:
        if ATTR_TEMPERATURE in kwargs:
            await self.call(f"{kwargs[ATTR_TEMPERATURE]:g}")

    async def async_set_hvac_mode(self, hvac_mode: HVACMode) -> None:
        mode = next(name for name, value in MODES.items() if value == hvac_mode)
        await self.call(mode)

    async def async_turn_on(self) -> None:
        await self.call("auto" if HVACMode.AUTO in self.hvac_modes else "heat")

    async def async_turn_off(self) -> None:
        await self.call("off")
