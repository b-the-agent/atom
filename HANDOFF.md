# DIY DeviceOS — Project Handoff

**Last updated:** 2026-12-07
**Branch:** `main` (pushed to `origin/main`, clean working tree)
**Repo convention:** Atomic commits pushed directly to `main` — no PRs or long-lived feature branches unless explicitly requested.

---

## 1. Current State (What's Built & Verified)

Everything built so far is committed atomically on `main` (`e9d7335..4ef08d6`) and pushed to `https://github.com/lordbagel42/diy-deviceos.git`:

| Commit | Summary |
| --- | --- |
| `e9d7335` | Scaffold Laravel for Go (`go.laravel.com v0.2.0`) with Inertia.js v3 + Svelte 5 + Tailwind v4 + pure-Go SQLite |
| `8323acb` | Add `@diy-deviceos/sdk` zero-dependency TypeScript SDK (`packages/sdk/`) |
| `0c3a3b6` | Add mock HTTP/SSE/WS test suite for `@diy-deviceos/sdk` |
| `22d06da` | Build Svelte 5 + Inertia v3 IoT Fleet Control Plane UI (`resources/js/`) |
| `10c2d7a` | Add SQLite migrations & models for `devices`, `api_tokens`, `device_events`, `device_variables` |
| `2c58fa5` | Add in-process `eventbus.Hub`, Bearer/`?token=` auth middleware, and WS/SSE stream handlers |
| `4f21ca6` | Add `/api/v1` REST handlers for tokens, devices, events, variables, and remote functions |
| `10288f8` | Wire Inertia `Dashboard` & `DeviceShow` routes + comprehensive Go feature tests |
| `3a87dcf` | Fix Inertia feature tests to parse initial HTML payload without `X-Inertia-Version` 409 conflict |
| `f7b8a10` | Add C++ Firmware Super SDK (`firmware/sdk/`) for PlatformIO, ESP32, and Arduino |
| `4ef08d6` | Add ESP32 CYD (`ESP32-2432S028R`) example project (`firmware/examples/esp32-cyd/`) |

### Subsystem Breakdown

1. **Hosted Control Plane (Laravel for Go + SQLite)**
   - **Database**: Pure-Go SQLite (`go.laravel.com/db/sqlite`), default `DATABASE_URL=sqlite:storage/database.sqlite`.
   - **Models & Migrations**: `devices`, `api_tokens` (SHA-256 hashed, scopes: `admin` / `fleet` / `device`), `device_events`, `device_variables`.
   - **Event Bus (`eventbus/hub.go`)**: Thread-safe in-memory pub/sub wired into `services.Services.Bus`. Supports Particle-style prefix matching (`""` or `"*"` = firehose; `"temp"` matches `"temp"` and `"temp/kitchen"`), optional fleet scoping, live WebSocket device presence tracking, and correlated remote function RPC calls.
   - **REST API (`routes/api.go`)**:
     - `POST/GET/DELETE /api/v1/tokens` (first token bootstraps unauthenticated; subsequent calls require `admin` scope)
     - `GET/POST /api/v1/devices`, `GET/PATCH/DELETE /api/v1/devices/{device}` (registration returns one-time device token)
     - `GET/POST /api/v1/events`, `GET /api/v1/events/stream` (SSE `event: device-event`)
     - `GET /api/v1/ws` (bidirectional JSON WebSocket: `device.hello`, `subscribe`, `unsubscribe`, `publish`, `variable.set`, `function.call`, `function.result`, `presence`, `ping`/`pong`)
     - `GET /api/v1/devices/{device}/variables`, `PUT /api/v1/devices/{device}/variables/{key}`
     - `POST /api/v1/devices/{device}/functions/{name}` (200 with return value, 503 if offline, 504 on timeout)
   - **Verification**: `go vet ./...` clean; `go test -v ./...` **8/8 passing** (including full WS/SSE/RPC tests).

2. **Control Plane Web UI (Inertia.js v3 + Svelte 5 + Tailwind v4)**
   - `resources/js/pages/Dashboard.svelte` (`GET /`): Fleet stats, live presence-updating device table, one-time token device registration modal, and live WebSocket Global Event Bus firehose with prefix filter, pause/clear, and quick publish.
   - `resources/js/pages/DeviceShow.svelte` (`GET /devices/{device}`): Live device presence, metadata edit/delete, variables inspector + inline setter, remote function invoker (return value, error, latency), per-device live event stream, and `@diy-deviceos/sdk` quick-connect snippet.
   - **Verification**: `npm run types:check` (`svelte-check`) 0 errors/warnings; `npm run build` clean.

3. **TypeScript SDK (`packages/sdk/` — `@diy-deviceos/sdk`)**
   - Zero runtime dependencies; works in **Node 22+, Bun, and Browsers**.
   - Full REST client (`devices`, `events`, `variables`, `functions`, `tokens`), auto-reconnecting WS `subscribe()` + `onPresence()`, `fetch`-based `streamSSE()`, and **`connectDevice()` Virtual Device mode** (so browsers, scripts, or a Vercel Board can join the fleet as first-class devices).
   - **Verification**: `npm run typecheck`, `npm run build`, and `npm test` (**6/6 passing**), plus a live end-to-end smoke test against the running Go server.

4. **C++ Firmware Super SDK (`firmware/sdk/`) & ESP32 CYD Demo (`firmware/examples/esp32-cyd/`)**
   - Valid as both a **PlatformIO library** (`library.json`) and an **Arduino library** (`library.properties`).
   - Features: ESP32 NVS (`Preferences`) credential storage, auto-reconnecting Wi-Fi, SoftAP + DNS + HTTP **captive portal** (`DeviceOS-Setup-XXXX` at `192.168.4.1`), 115200-baud **Serial CLI**, and Particle-style `DeviceOS.variable()`, `DeviceOS.function()`, `DeviceOS.publish()`, `DeviceOS.subscribe()`.
   - CYD demo wires onboard active-LOW RGB LED (GPIO 4/16/17), LDR light sensor (GPIO 34), BOOT button (GPIO 0: short press emits `cyd/button`, 3s hold starts captive portal), `rgb`/`blink`/`reboot` functions, and `cyd/` event subscription.
   - **Verification**: Protocol alignment verified against `handlers/ws/ws.go`; native C++17 unit tests (`firmware/sdk/test/test_protocol.cpp`) **6/6 passing** with `clang++ -std=c++17 -Wall -Wextra -Werror`; strict `-fsyntax-only` passing for both `-DESP32` and non-ESP32 Arduino targets.

---

## 2. Swarm Status

All workstreams for Phase 1 (Control Plane + Svelte UI + TS SDK) and Phase 2 (C++ Firmware SDK + ESP32 CYD) are **complete**:

| Worker | Role | State | Outcome |
| --- | --- | --- | --- |
| `backend` | Laravel Go backend & tests | `killed` (done) | 5 atomic commits landed & pushed to `main` |
| `frontend` | Svelte 5 + Inertia UI | `killed` (done) | 1 atomic commit landed & pushed to `main` |
| `sdk` | `@diy-deviceos/sdk` TS SDK | `killed` (done) | 2 atomic commits landed & pushed to `main` |
| `verifier` | Phase 1 E2E & contract verifier | `killed` (done) | Caught Inertia 409 test issue; verified fix + live E2E |
| `firmware` | C++ Firmware SDK & CYD demo | `killed` (done) | 2 atomic commits landed & pushed to `main` |
| `fw-verifier` | Phase 2 protocol & C++ verifier | `killed` (done) | Verified protocol alignment, C++ tests & Go tests |
| `monitor` | Stall monitor | active (idle) | Standing by; notified `[done]` |

All isolated worker workspaces were cleaned up via `kill` after their commits were cherry-picked/merged onto `main` and pushed.

---

## 3. Environment & Tooling Installed Locally

- **Go 1.27.4**: `~/.local/go` (symlinked to `~/.local/bin/go` and `~/.local/bin/gofmt`)
- **Laravel CLI 0.5.2**: `~/.laravel/bin/laravel` (symlinked to `~/.local/bin/laravel`)
- **Node v26.10.0 / npm / pnpm / bun / uv**: already present
- **PlatformIO Core 6.2.0**: installed via `uv tool install platformio` (`pio`)
- **GitHub auth**: configured via `gh auth setup-git` (pushes directly to `origin/main`)
- **Hardware detected**: ESP32 CYD connected at `/dev/cu.usbserial-140`

### Immediate Local Blocker (Disk Space)
- `/System/Volumes/Data` currently has only **~476 MiB free** (`100%` capacity).
- PlatformIO resolved `ArduinoJson@7.4.3` and `WebSockets@2.7.3`, but `pio run` hit `[Errno 28] No space left on device` while downloading the ~1.5 GB `toolchain-riscv32-esp` / ESP32 toolchain.
- **Action needed**: Free **~2–3 GB** on macOS, then run the flash/compile commands below to test live on the CYD.

---

## 4. What's Left / Roadmap

### Immediate Next Steps
1. **Free ~2–3 GB disk space & flash the ESP32 CYD**:
   ```sh
   cd firmware/examples/esp32-cyd
   pio run -t upload --upload-port /dev/cu.usbserial-140
   pio device monitor --port /dev/cu.usbserial-140 --baud 115200
   ```
   Boot the local server (`laravel migrate && npm run dev`), register the CYD in `http://localhost:8000`, and provision Wi-Fi + cloud URL/token via the `DeviceOS-Setup-XXXX` captive portal or serial CLI (`wifi set <ssid> <pass>`, `cloud set http://<mac-lan-ip>:8000 <token>`).
2. **CYD TFT Display UI (optional)**: Add `TFT_eSPI` support to `firmware/examples/esp32-cyd` so the CYD screen displays live Wi-Fi status, cloud connection state, last received Event Bus message, and touch controls.

### Planned Product Features (Not Yet Started)
3. **Remote OTA Firmware System & Fleet Rollouts**:
   - Firmware binary upload & artifact storage (`firmware_releases` table + SHA-256 checksums + version tags).
   - Fleet rollout campaigns (`ota_rollouts` / `ota_jobs` with staged/canary percentages, target fleet, status tracking).
   - WebSocket `ota.available` push + authenticated HTTP binary download endpoint (`/api/v1/firmware/{release}/download`).
   - C++ SDK `DeviceOSOTA` module using ESP32 `HTTPUpdate` / `Update.h` with rollback safety (`esp_ota_mark_app_valid_cancel_rollback`).
   - Svelte UI for uploading `.bin` builds, triggering fleet rollouts, and watching per-device flash progress.
4. **Vercel Board / Webhook & External Bridges**:
   - First-class bridge package/example using `@diy-deviceos/sdk` (`connectDevice` + `subscribe`/`publish`) to sync fleet events, alerts, and commands directly to a Vercel Board or external webhooks.
5. **Production Hardening**:
   - Optional user authentication on the web Control Plane UI (currently auto-provisions a local control-plane token for frictionless dev UX).
   - PostgreSQL / Redis pub-sub driver option for `eventbus.Hub` when scaling beyond a single Go binary.
   - Device token rotation & revocation UI in `DeviceShow.svelte`.

---

## 5. Quick Start Commands

```sh
# 1. Run database migrations & start full dev stack (Go server + queue + Vite)
laravel migrate
npm run dev

# 2. Run all verification suites
go vet ./... && go test -v ./...
npm run types:check && npm run build
(cd packages/sdk && npm run typecheck && npm run build && npm test)
```
