"""Sign in to Atom: register Home Assistant as an OAuth client, then authorize it."""

from __future__ import annotations

import logging
from collections.abc import Mapping
from typing import Any

import probatio
from aiohttp import ClientError
from homeassistant.config_entries import SOURCE_REAUTH, ConfigFlowResult
from homeassistant.const import CONF_URL
from homeassistant.helpers.aiohttp_client import async_get_clientsession
from homeassistant.helpers.config_entry_oauth2_flow import (
    MY_AUTH_CALLBACK_PATH,
    AbstractOAuth2FlowHandler,
    async_register_implementation,
)

from . import implementation
from .const import CONF_CLIENT_ID, DEFAULT_URL, DOMAIN, SCOPES

_LOGGER = logging.getLogger(__name__)


class AtomConfigFlow(AbstractOAuth2FlowHandler, domain=DOMAIN):
    DOMAIN = DOMAIN
    VERSION = 1

    def __init__(self) -> None:
        super().__init__()
        self.url = DEFAULT_URL
        self.client_id = ""

    @property
    def logger(self) -> logging.Logger:
        return _LOGGER

    @property
    def extra_authorize_data(self) -> dict[str, Any]:
        return {"scope": " ".join(SCOPES)}

    async def async_step_user(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        # Atom only redirects to https or loopback addresses, and My Home Assistant gives an https one.
        if "my" not in self.hass.config.components:
            return self.async_abort(reason="my_required")

        errors: dict[str, str] = {}
        if user_input is not None:
            self.url = user_input[CONF_URL].rstrip("/")
            try:
                self.client_id = await self._register()
            except (ClientError, TimeoutError, KeyError, ValueError) as err:
                _LOGGER.info("Could not register with Atom at %s: %s", self.url, err)
                errors["base"] = "cannot_connect"
            else:
                self.flow_impl = implementation(self.hass, self.url, self.client_id)
                async_register_implementation(self.hass, DOMAIN, self.flow_impl)
                return await self.async_step_auth()

        return self.async_show_form(
            step_id="user",
            data_schema=probatio.Schema({probatio.Required(CONF_URL, default=self.url): str}),
            errors=errors,
        )

    async def _register(self) -> str:
        """Register this Home Assistant with Atom and return its client ID."""
        session = async_get_clientsession(self.hass)
        async with session.get(f"{self.url}/.well-known/oauth-authorization-server") as resp:
            resp.raise_for_status()
            metadata = await resp.json()
        async with session.post(
            metadata["registration_endpoint"],
            json={
                "client_name": "Home Assistant",
                "redirect_uris": [MY_AUTH_CALLBACK_PATH],
                "grant_types": ["authorization_code", "refresh_token"],
                "response_types": ["code"],
                "token_endpoint_auth_method": "none",
            },
        ) as resp:
            resp.raise_for_status()
            return (await resp.json())["client_id"]

    async def async_oauth_create_entry(self, data: dict[str, Any]) -> ConfigFlowResult:
        data = {**data, CONF_URL: self.url, CONF_CLIENT_ID: self.client_id}
        if self.source == SOURCE_REAUTH:
            return self.async_update_reload_and_abort(self._get_reauth_entry(), data=data)

        resp = await async_get_clientsession(self.hass).get(
            f"{self.url}/api/v1/team",
            headers={"Authorization": f"Bearer {data['token']['access_token']}"},
        )
        team = (await resp.json()).get("team", {}) if resp.status < 400 else {}
        return self.async_create_entry(title=team.get("name") or "Atom", data=data)

    async def async_step_reauth(self, entry_data: Mapping[str, Any]) -> ConfigFlowResult:
        self.url = entry_data[CONF_URL]
        return await self.async_step_reauth_confirm()

    async def async_step_reauth_confirm(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        if user_input is None:
            return self.async_show_form(step_id="reauth_confirm")
        return await self.async_step_user({CONF_URL: self.url})
