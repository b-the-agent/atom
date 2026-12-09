"""Signing in to Atom, and keeping a fleet's devices in sync."""

import json
import time
from unittest.mock import patch
from urllib.parse import parse_qs, urlparse

from homeassistant.config_entries import SOURCE_USER
from homeassistant.core import HomeAssistant
from homeassistant.data_entry_flow import FlowResultType
from homeassistant.helpers import config_entry_oauth2_flow
from homeassistant.helpers import device_registry as dr
from homeassistant.helpers import entity_registry as er
from homeassistant.setup import async_setup_component
from pytest_homeassistant_custom_component.common import MockConfigEntry

from custom_components.atom.const import DOMAIN

URL = "https://atom.example"
API = f"{URL}/api/v1"


def device(id, uid, name, components, variables, online=True):
    return {
        "id": id,
        "uid": uid,
        "name": name,
        "fleet": "home",
        "approval": "approved",
        "online": online,
        "platform": "esp32",
        "firmware_version": "1.0.0",
        "components": components,
        "variables": variables,
    }


PUMP = device(
    1,
    "dev_pump",
    "Pump box",
    [{"name": "pump", "type": "switch", "function": "pump", "states": {"power": "pump"}}],
    {"pump": True},
)
LAMP = device(
    2,
    "dev_lamp",
    "Desk",
    [
        {
            "name": "lamp",
            "type": "light",
            "function": "lamp",
            "states": {"power": "lamp", "brightness": "lamp.brightness", "color": "lamp.color"},
        },
        {"name": "temperature", "type": "sensor", "states": {"value": "temperature"}, "attrs": {"unit": "°C"}},
    ],
    {"lamp": True, "lamp.brightness": 40, "lamp.color": 0xFF8800, "temperature": 21.5},
)


def event(name, device_id):
    return {"type": "event", "event": {"name": name, "data": json.dumps({"id": device_id})}}


async def test_signs_in_by_registering_itself_and_asking_for_device_permissions(
    hass: HomeAssistant, aioclient_mock, hass_client_no_auth, current_request_with_host
) -> None:
    hass.config.components.add("my")
    assert await async_setup_component(hass, "auth", {})
    aioclient_mock.get(
        f"{URL}/.well-known/oauth-authorization-server", json={"registration_endpoint": f"{URL}/oauth/register"}
    )
    aioclient_mock.post(f"{URL}/oauth/register", json={"client_id": "mcp_abc"}, status=201)

    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": SOURCE_USER})
    result = await hass.config_entries.flow.async_configure(result["flow_id"], {"url": URL + "/"})
    assert result["type"] is FlowResultType.EXTERNAL_STEP

    registration = aioclient_mock.mock_calls[1][2]
    assert registration["redirect_uris"] == ["https://my.home-assistant.io/redirect/oauth"]
    authorize = parse_qs(urlparse(result["url"]).query)
    assert result["url"].startswith(f"{URL}/oauth/authorize?")
    assert authorize["client_id"] == ["mcp_abc"]
    assert authorize["scope"] == ["devices:read devices:control"]
    assert authorize["code_challenge_method"] == ["S256"]

    state = config_entry_oauth2_flow._encode_jwt(
        hass, {"flow_id": result["flow_id"], "redirect_uri": "https://my.home-assistant.io/redirect/oauth"}
    )
    client = await hass_client_no_auth()
    assert (await client.get(f"/auth/external/callback?code=code_1&state={state}")).status == 200

    aioclient_mock.post(
        f"{URL}/oauth/token",
        json={"access_token": "dos_1", "refresh_token": "rt_1", "expires_in": 3600, "token_type": "Bearer"},
    )
    aioclient_mock.get(f"{API}/team", json={"team": {"name": "Ray's team"}})
    aioclient_mock.get(f"{API}/devices", json={"devices": []})
    with patch("custom_components.atom.hub.AtomHub.start"):
        result = await hass.config_entries.flow.async_configure(result["flow_id"])

    assert result["type"] is FlowResultType.CREATE_ENTRY
    assert result["title"] == "Ray's team"
    assert result["data"]["url"] == URL
    assert result["data"]["client_id"] == "mcp_abc"
    token_request = next(c[2] for c in aioclient_mock.mock_calls if str(c[1]).endswith("/oauth/token"))
    assert len(token_request["code_verifier"]) >= 43
    assert "client_secret" not in token_request


async def test_devices_join_change_and_leave_with_their_fleet(hass: HomeAssistant, aioclient_mock) -> None:
    entry = MockConfigEntry(
        domain=DOMAIN,
        data={
            "auth_implementation": "atom_mcp_abc",
            "token": {"access_token": "dos_1", "refresh_token": "rt_1", "expires_at": time.time() + 3600},
            "url": URL,
            "client_id": "mcp_abc",
        },
    )
    entry.add_to_hass(hass)
    aioclient_mock.get(
        f"{API}/devices",
        json={
            "devices": [PUMP, device(9, "dev_new", "Unapproved", PUMP["components"], {}) | {"approval": "quarantined"}]
        },
    )
    # Stands in for the live socket connecting; the test feeds its frames to hub.handle.
    with patch("custom_components.atom.hub.AtomHub.start", lambda hub: hub._set_connected(True)):
        assert await hass.config_entries.async_setup(entry.entry_id)
    hub = entry.runtime_data
    devices = dr.async_get(hass)
    entities = er.async_get(hass)

    # Quarantined devices wait for approval in Atom.
    assert devices.async_get_device_by_identifier((DOMAIN, "dev_new"), entry.entry_id) is None
    assert hass.states.get("switch.pump_box_pump").state == "on"

    # Live values arrive on the socket.
    await hub.handle({"type": "device.update", "device_id": 1, "variables": {"pump": False}})
    assert hass.states.get("switch.pump_box_pump").state == "off"
    await hub.handle({"type": "presence", "device_id": 1, "online": False})
    assert hass.states.get("switch.pump_box_pump").state == "unavailable"
    await hub.handle({"type": "presence", "device_id": 1, "online": True})

    # Controls run the component's function.
    aioclient_mock.post(f"{API}/devices/1/functions/pump", json={"return_value": 1})
    await hass.services.async_call("switch", "turn_on", {"entity_id": "switch.pump_box_pump"}, blocking=True)
    assert aioclient_mock.mock_calls[-1][2] == {"arg": "on"}

    # A device added to the fleet in Atom shows up with its entities.
    aioclient_mock.get(f"{API}/devices/2", json={"device": LAMP})
    await hub.handle(event("atom/device/added", 2))
    await hass.async_block_till_done()
    assert devices.async_get_device_by_identifier((DOMAIN, "dev_lamp"), entry.entry_id).name == "Desk"
    lamp = hass.states.get("light.desk_lamp")
    assert lamp.state == "on"
    assert lamp.attributes["brightness"] == 102
    assert lamp.attributes["rgb_color"] == (255, 136, 0)
    assert hass.states.get("sensor.desk_temperature").state == "21.5"

    aioclient_mock.post(f"{API}/devices/2/functions/lamp", json={"return_value": 40})
    await hass.services.async_call(
        "light", "turn_on", {"entity_id": "light.desk_lamp", "rgb_color": [0, 0, 255], "brightness": 255}, blocking=True
    )
    assert [c[2] for c in aioclient_mock.mock_calls[-2:]] == [{"arg": "#0000ff"}, {"arg": "100%"}]

    # New firmware without the sensor, and a rename, update what's there.
    aioclient_mock.clear_requests()
    aioclient_mock.get(
        f"{API}/devices/2", json={"device": LAMP | {"name": "Desk lamp", "components": LAMP["components"][:1]}}
    )
    await hub.handle(event("atom/device/updated", 2))
    await hass.async_block_till_done()
    assert entities.async_get("sensor.desk_temperature") is None
    assert hass.states.get("light.desk_lamp") is not None
    assert devices.async_get_device_by_identifier((DOMAIN, "dev_lamp"), entry.entry_id).name == "Desk lamp"

    # A device that leaves the fleet leaves Home Assistant.
    await hub.handle(event("atom/device/removed", 2))
    await hass.async_block_till_done()
    assert devices.async_get_device_by_identifier((DOMAIN, "dev_lamp"), entry.entry_id) is None
    assert entities.async_get("light.desk_lamp") is None
