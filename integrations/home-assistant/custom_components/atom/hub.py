"""Atom's REST API and live socket, and the device list Home Assistant mirrors."""

from __future__ import annotations

import asyncio
import json
import logging
from collections.abc import Callable
from typing import Any
from urllib.parse import quote

from aiohttp import ClientError, ClientResponseError, WSMsgType
from homeassistant.config_entries import ConfigEntry
from homeassistant.core import HomeAssistant, callback
from homeassistant.exceptions import HomeAssistantError
from homeassistant.helpers import device_registry as dr
from homeassistant.helpers.aiohttp_client import async_get_clientsession
from homeassistant.helpers.config_entry_oauth2_flow import OAuth2Session
from homeassistant.helpers.device_registry import DeviceInfo
from homeassistant.helpers.dispatcher import async_dispatcher_send

from .const import DOMAIN

_LOGGER = logging.getLogger(__name__)

MAX_RETRY_DELAY = 60


def visible(device: dict[str, Any]) -> bool:
    """Quarantined and denied devices stay out of Home Assistant until approved."""
    return device.get("approval") in (None, "", "approved")


def device_info(device: dict[str, Any]) -> DeviceInfo:
    return DeviceInfo(
        identifiers={(DOMAIN, device["uid"])},
        name=device["name"],
        manufacturer="Atom",
        model=device.get("platform") or None,
        sw_version=device.get("firmware_version") or None,
        serial_number=device["uid"],
    )


class AtomHub:
    """Keeps Atom's devices for one config entry and tells entities when they change.

    Atom announces devices joining, changing, and leaving the token's fleet as
    atom/device/added, updated, and removed events, so a device added in Atom
    appears here without setup, and one removed or moved away disappears.
    """

    def __init__(self, hass: HomeAssistant, entry: ConfigEntry, session: OAuth2Session, url: str) -> None:
        self.hass = hass
        self.entry = entry
        self.session = session
        self.url = url.rstrip("/")
        self.devices: dict[int, dict[str, Any]] = {}
        self.entity_ids: set[str] = set()
        self.connected = False
        self._listeners: dict[int, set[Callable[[], None]]] = {}

    @property
    def signal_device(self) -> str:
        """Dispatcher signal platforms listen on to create a device's entities."""
        return f"{DOMAIN}_{self.entry.entry_id}_device"

    async def request(self, method: str, path: str, **kwargs: Any) -> Any:
        resp = await self.session.async_request(method, f"{self.url}/api/v1{path}", **kwargs)
        resp.raise_for_status()
        return await resp.json()

    async def async_load(self) -> None:
        data = await self.request("GET", "/devices")
        self.devices = {d["id"]: d for d in data["devices"] if visible(d)}

    async def call(self, device_id: int, function: str, arg: str) -> None:
        """Run a device function, the way every Atom control works."""
        try:
            resp = await self.session.async_request(
                "POST",
                f"{self.url}/api/v1/devices/{device_id}/functions/{quote(function, safe='')}",
                json={"arg": arg},
            )
            body = await resp.json(content_type=None)
        except (ClientError, TimeoutError, ValueError) as err:
            raise HomeAssistantError(f"Could not reach Atom: {err}") from err
        if resp.status >= 400:
            raise HomeAssistantError((body or {}).get("message") or f"Atom refused the call ({resp.status})")
        if isinstance(body, dict) and body.get("error"):
            raise HomeAssistantError(body["error"])

    @callback
    def listen(self, device_id: int, update: Callable[[], None]) -> Callable[[], None]:
        self._listeners.setdefault(device_id, set()).add(update)
        return lambda: self._listeners.get(device_id, set()).discard(update)

    @callback
    def _notify(self, device_id: int) -> None:
        for update in list(self._listeners.get(device_id, ())):
            update()

    def start(self) -> None:
        self.entry.async_create_background_task(self.hass, self._run(), f"{DOMAIN} live socket")

    async def _run(self) -> None:
        delay = 1
        ws_url = self.url.replace("https://", "wss://", 1).replace("http://", "ws://", 1) + "/api/v1/ws"
        while True:
            try:
                await self.session.async_ensure_token_valid()
                headers = {"Authorization": f"Bearer {self.session.token['access_token']}"}
                async with async_get_clientsession(self.hass).ws_connect(ws_url, headers=headers, heartbeat=25) as ws:
                    await ws.send_json({"type": "subscribe", "prefix": "atom/device/"})
                    # Catch up on whatever changed while the socket was down.
                    await self.reconcile()
                    self._set_connected(True)
                    delay = 1
                    async for msg in ws:
                        if msg.type == WSMsgType.TEXT:
                            await self.handle(msg.json())
                        elif msg.type in (WSMsgType.ERROR, WSMsgType.CLOSE):
                            break
            except asyncio.CancelledError:
                raise
            except Exception as err:  # noqa: BLE001 - the socket must keep retrying whatever failed
                _LOGGER.debug("Atom socket closed: %s", err)
            self._set_connected(False)
            await asyncio.sleep(delay)
            delay = min(delay * 2, MAX_RETRY_DELAY)

    @callback
    def _set_connected(self, connected: bool) -> None:
        if self.connected == connected:
            return
        self.connected = connected
        for device_id in list(self.devices):
            self._notify(device_id)

    async def handle(self, frame: dict[str, Any]) -> None:
        kind = frame.get("type")
        if kind == "presence":
            if device := self.devices.get(frame.get("device_id")):
                device["online"] = bool(frame.get("online"))
                self._notify(device["id"])
        elif kind == "device.update":
            device = self.devices.get(frame.get("device_id"))
            if device is None:
                return
            if "components" in frame:
                await self.refresh(device["id"])
                return
            device.setdefault("variables", {}).update(frame.get("variables") or {})
            self._notify(device["id"])
        elif kind == "event":
            await self._handle_event(frame.get("event") or {})

    async def _handle_event(self, event: dict[str, Any]) -> None:
        name = event.get("name")
        if name not in ("atom/device/added", "atom/device/updated", "atom/device/removed"):
            return
        try:
            data = json.loads(event.get("data") or "{}")
            device_id = int(data["id"])
        except (ValueError, KeyError, TypeError):
            return
        if name == "atom/device/removed":
            self.remove(device_id)
        else:
            await self.refresh(device_id)

    async def reconcile(self) -> None:
        """Bring the device list in line with Atom after a (re)connect."""
        data = await self.request("GET", "/devices")
        current = {d["id"]: d for d in data["devices"] if visible(d)}
        for device_id in set(self.devices) - set(current):
            self.remove(device_id)
        for device in current.values():
            self._apply(device)

    async def refresh(self, device_id: int) -> None:
        try:
            device = await self.request("GET", f"/devices/{device_id}")
        except ClientResponseError as err:
            if err.status in (403, 404):
                self.remove(device_id)
                return
            raise
        device = device.get("device", device)
        if visible(device):
            self._apply(device)
        else:
            self.remove(device_id)

    @callback
    def _apply(self, device: dict[str, Any]) -> None:
        old = self.devices.get(device["id"])
        self.devices[device["id"]] = device
        if old is not None:
            registry = dr.async_get(self.hass)
            if entry := registry.async_get_device_by_identifier((DOMAIN, device["uid"]), self.entry.entry_id):
                registry.async_update_device(
                    entry.id,
                    name=device["name"],
                    model=device.get("platform") or None,
                    sw_version=device.get("firmware_version") or None,
                )
            # Entities whose component is gone remove themselves here.
            self._notify(device["id"])
        # Platforms create entities for components they haven't seen yet.
        async_dispatcher_send(self.hass, self.signal_device, device)

    @callback
    def remove(self, device_id: int) -> None:
        device = self.devices.pop(device_id, None)
        if device is None:
            return
        registry = dr.async_get(self.hass)
        if entry := registry.async_get_device_by_identifier((DOMAIN, device["uid"]), self.entry.entry_id):
            registry.async_update_device(entry.id, remove_config_entry_id=self.entry.entry_id)
        self._listeners.pop(device_id, None)
