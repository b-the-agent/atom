# `@diy-deviceos/cli` (`atom`)

Ergonomic, zero-bloat terminal CLI for **Atom** (DIY DeviceOS) built with Bun and `@diy-deviceos/sdk`.

Manage devices, variables, remote functions, live pub/sub event streams, firmware releases, OTA deployments (with live progress bars), USB serial provisioning, and simulated test devices — all from your terminal, with crisp ANSI tables and `--json` output on every command.

## Installation

```bash
curl -fsSL https://atom.raygen.dev/cli/install.sh | sh
atom login
```

The installer puts `atom` in `~/.local/bin` (`ATOM_INSTALL_DIR` changes that). Before every command, an installed `atom` checks the HTTPS server it is configured for (config file or `ATOM_URL`, not a one-off `--url`) and replaces itself with the server's build when they differ, then runs the command on the new build. Set `ATOM_NO_UPDATE=1` to skip the check, or run `atom update` to update without running anything else.

## Development

```bash
cd packages/cli
bun install

# Run directly in dev mode
bun run dev -- --help

# Compile a standalone single-file binary for macOS / Linux
bun run build:bin
./dist/atom --help

# Build the binaries and manifest the server hosts under /cli (the Dockerfile runs this)
bun run build:release
```

## Configuration

Config is stored at `~/.config/atom/config.json` (or `$XDG_CONFIG_HOME/atom/config.json`, overridable via `ATOM_CONFIG` or `DEVICEOS_CONFIG`).

Precedence (highest to lowest):
1. CLI flags: `--url`, `--token`
2. Environment variables: `ATOM_URL` / `ATOM_TOKEN` (with fallback to `DEVICEOS_URL` / `DEVICEOS_TOKEN`)
3. Config file: `~/.config/atom/config.json`

```bash
# Prints a code and opens the browser, where you approve it while signed in to Atom.
# The CLI gets a token for your current team that reaches as far as your role does.
atom login
atom login --url http://localhost:8080 --no-browser

# Or save a token from Team settings → API tokens
atom login --token <your-token>

# Or configure directly
atom config set --url http://localhost:8080 --token <your-token>
atom config show
atom config path
```

## Command Reference

### Status & Tokens
```bash
atom status
atom status --json

atom tokens list
atom tokens create ci-deployer --scope fleet
atom tokens delete 5
```

### Devices, Variables & Remote Functions
Devices can be referenced by **numeric ID**, **UID**, or **exact name**:

```bash
atom devices list [--fleet greenhouse] [--platform esp32-cyd]
atom devices get greenhouse-01
atom devices create cyd-desk --fleet lab --platform esp32-cyd
atom devices update cyd-desk --fleet prod
atom devices delete cyd-desk

atom vars get cyd-desk
atom vars get cyd-desk temp
atom vars set cyd-desk target_temp 22.5

atom call cyd-desk rgb "255,0,128" --timeout 5000
```

### Event Bus (Pub / Sub)
```bash
atom pub cyd/rgb '{"r":0,"g":255,"b":128}' --fleet lab
atom sub cyd/ --fleet lab          # WebSocket stream
atom sub temp/ --sse               # Fetch-based SSE stream
```

### Firmware Releases & OTA Updates
```bash
# Upload a compiled firmware binary
atom ota upload firmware.bin --version 1.2.0 --platform esp32-cyd --fleet lab --notes "TFT RGB"

# List or delete releases
atom ota releases
atom ota releases delete 7

# Check deployment history
atom ota status
atom ota status --device cyd-desk

# Flash a single device and watch live WS progress bar
atom ota flash cyd-desk 7 --watch

# Roll out to an entire fleet
atom ota rollout lab 7 --online-only --watch

# One-command PlatformIO build -> upload -> flash -> watch
atom ota build-and-flash cyd-desk \
  --project firmware/examples/esp32-cyd \
  --version 1.2.1 \
  --platform esp32-cyd \
  --fleet lab
```

### USB Serial & Simulated Devices
```bash
# Discover connected USB serial ports
atom serial list

# Provision an ESP32 running DeviceOS over USB serial (115200 baud)
atom serial provision \
  --port /dev/cu.usbserial-0001 \
  --ssid MyWiFi --pass MySecret \
  --url http://192.168.1.50:8080 --token <device-token>

# Open serial monitor (uses PlatformIO or screen)
atom serial monitor --port /dev/cu.usbserial-0001 --baud 115200

# Simulate a device for testing apps without hardware (no OTA or provisioning)
atom virtual-device \
  --token <device-token> \
  --var temp=21.5 --var mode=auto \
  --fn ping=pong --fn echo='$arg'
```

## Global Flags

| Flag | Description |
| --- | --- |
| `--url <url>`, `-u` | Override server URL (`ATOM_URL` / `DEVICEOS_URL`) |
| `--token <tok>`, `-t` | Override API token (`ATOM_TOKEN` / `DEVICEOS_TOKEN`) |
| `--json`, `-j` | Output machine-readable JSON |
| `--no-color` | Disable ANSI colors |
| `--help`, `-h` | Show usage help |
| `--version`, `-v` | Show CLI version |
