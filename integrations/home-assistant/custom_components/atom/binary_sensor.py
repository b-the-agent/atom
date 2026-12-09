"""Atom binary sensors, and battery alarms."""

from __future__ import annotations

from homeassistant.components.binary_sensor import BinarySensorDeviceClass, BinarySensorEntity
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity_platform import AddEntitiesCallback

from .entity import AtomEntity, setup_platform, truthy


async def async_setup_entry(hass: HomeAssistant, entry, async_add_entities: AddEntitiesCallback) -> None:
    await setup_platform(hass, entry.runtime_data, async_add_entities, build)


def device_class(name: str | None) -> BinarySensorDeviceClass | None:
    try:
        return BinarySensorDeviceClass(name) if name else None
    except ValueError:
        return None


def build(hub, device):
    for c in device.get("components") or []:
        states = c.get("states") or {}
        if c["type"] == "binary_sensor":
            yield AtomBinarySensor(hub, device, c, "active", "", device_class((c.get("attrs") or {}).get("class")))
        elif c["type"] == "battery":
            yield AtomBinarySensor(hub, device, c, "low", "low", BinarySensorDeviceClass.BATTERY)
            if "charging" in states:
                yield AtomBinarySensor(hub, device, c, "charging", "charging", BinarySensorDeviceClass.BATTERY_CHARGING)


class AtomBinarySensor(AtomEntity, BinarySensorEntity):
    def __init__(self, hub, device, component, state: str, role: str, cls: BinarySensorDeviceClass | None) -> None:
        super().__init__(hub, device, component, role)
        self._state = state
        self._attr_device_class = cls

    @property
    def is_on(self) -> bool | None:
        value = self.value(self._state)
        return None if value is None else truthy(value)
