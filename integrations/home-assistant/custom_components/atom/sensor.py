"""Atom sensors, batteries, and counters."""

from __future__ import annotations

from typing import Any

from homeassistant.components.sensor import SensorDeviceClass, SensorEntity, SensorStateClass
from homeassistant.const import PERCENTAGE, UnitOfElectricPotential, UnitOfTemperature
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, setup_platform

UNIT_CLASSES = {
    UnitOfTemperature.CELSIUS: SensorDeviceClass.TEMPERATURE,
    UnitOfTemperature.FAHRENHEIT: SensorDeviceClass.TEMPERATURE,
    UnitOfElectricPotential.VOLT: SensorDeviceClass.VOLTAGE,
    "hPa": SensorDeviceClass.PRESSURE,
    "lx": SensorDeviceClass.ILLUMINANCE,
}


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def build(hub, device):
    for c in device.get("components") or []:
        attrs = c.get("attrs") or {}
        if c["type"] == "sensor":
            yield AtomSensor(hub, device, c, "value", unit=attrs.get("unit"))
        elif c["type"] == "battery":
            yield AtomSensor(hub, device, c, "percent", "", PERCENTAGE, SensorDeviceClass.BATTERY)
            yield AtomSensor(
                hub, device, c, "voltage", "voltage", UnitOfElectricPotential.VOLT, SensorDeviceClass.VOLTAGE
            )
        elif c["type"] == "counter":
            yield AtomSensor(
                hub, device, c, "total", "", attrs.get("unit"), state_class=SensorStateClass.TOTAL_INCREASING
            )
            yield AtomSensor(hub, device, c, "rate", "rate", attrs.get("rate_unit"))


class AtomSensor(AtomEntity, SensorEntity):
    def __init__(
        self,
        hub,
        device,
        component,
        state: str,
        role: str = "",
        unit: str | None = None,
        device_class: SensorDeviceClass | None = None,
        state_class: SensorStateClass = SensorStateClass.MEASUREMENT,
    ) -> None:
        super().__init__(hub, device, component, role)
        self._state = state
        self._attr_native_unit_of_measurement = unit or None
        self._attr_device_class = device_class or UNIT_CLASSES.get(unit or "")
        self._attr_state_class = state_class

    @property
    def native_value(self) -> Any:
        value = self.value(self._state)
        if isinstance(value, bool) or not isinstance(value, (int, float)):
            return None
        return value
