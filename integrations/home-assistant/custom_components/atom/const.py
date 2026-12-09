"""Constants for the Atom integration."""

DOMAIN = "atom"

CONF_CLIENT_ID = "client_id"
DEFAULT_URL = "https://atom.raygen.dev"

# What Home Assistant asks for at sign-in. The member picks the fleet on Atom's consent page.
SCOPES = ["devices:read", "devices:control"]

PLATFORMS = [
    "binary_sensor",
    "climate",
    "cover",
    "fan",
    "light",
    "number",
    "select",
    "sensor",
    "siren",
    "switch",
    "text",
    "valve",
]
