"""Atom devices in Home Assistant, kept in sync with a fleet."""

from __future__ import annotations

from aiohttp import ClientError, ClientResponseError
from homeassistant.config_entries import ConfigEntry
from homeassistant.const import CONF_URL
from homeassistant.core import HomeAssistant
from homeassistant.exceptions import ConfigEntryAuthFailed, ConfigEntryNotReady
from homeassistant.helpers import device_registry as dr
from homeassistant.helpers.config_entry_oauth2_flow import (
    LocalOAuth2ImplementationWithPkce,
    OAuth2Session,
    OAuth2TokenRequestReauthError,
    async_register_implementation,
)

from .const import CONF_CLIENT_ID, DOMAIN, PLATFORMS
from .hub import AtomHub

type AtomConfigEntry = ConfigEntry[AtomHub]


def implementation(hass: HomeAssistant, url: str, client_id: str) -> LocalOAuth2ImplementationWithPkce:
    """The OAuth client Atom registered for this Home Assistant, which has no secret."""
    url = url.rstrip("/")
    return LocalOAuth2ImplementationWithPkce(
        hass, f"{DOMAIN}_{client_id}", client_id, f"{url}/oauth/authorize", f"{url}/oauth/token"
    )


async def async_setup_entry(hass: HomeAssistant, entry: AtomConfigEntry) -> bool:
    impl = implementation(hass, entry.data[CONF_URL], entry.data[CONF_CLIENT_ID])
    async_register_implementation(hass, DOMAIN, impl)
    session = OAuth2Session(hass, entry, impl)

    hub = AtomHub(hass, entry, session, entry.data[CONF_URL])
    try:
        await session.async_ensure_token_valid()
        await hub.async_load()
    except OAuth2TokenRequestReauthError as err:
        raise ConfigEntryAuthFailed("Atom no longer accepts this sign-in") from err
    except ClientResponseError as err:
        if err.status in (401, 403):
            raise ConfigEntryAuthFailed("Atom no longer accepts this sign-in") from err
        raise ConfigEntryNotReady(f"Atom answered {err.status}") from err
    except (ClientError, TimeoutError) as err:
        raise ConfigEntryNotReady(f"Could not reach Atom: {err}") from err

    entry.runtime_data = hub

    # Devices removed from the fleet while Home Assistant was off go away now.
    registry = dr.async_get(hass)
    uids = {d["uid"] for d in hub.devices.values()}
    for device in dr.async_entries_for_config_entry(registry, entry.entry_id):
        if not any(domain == DOMAIN and uid in uids for domain, uid in device.identifiers):
            registry.async_update_device(device.id, remove_config_entry_id=entry.entry_id)

    await hass.config_entries.async_forward_entry_setups(entry, PLATFORMS)
    hub.start()
    return True


async def async_unload_entry(hass: HomeAssistant, entry: AtomConfigEntry) -> bool:
    return await hass.config_entries.async_unload_platforms(entry, PLATFORMS)


async def async_remove_config_entry_device(hass: HomeAssistant, entry: AtomConfigEntry, device: dr.DeviceEntry) -> bool:
    """Let people delete a device Atom no longer has; Atom owns the ones it does."""
    uids = {d["uid"] for d in entry.runtime_data.devices.values()}
    return not any(domain == DOMAIN and uid in uids for domain, uid in device.identifiers)
