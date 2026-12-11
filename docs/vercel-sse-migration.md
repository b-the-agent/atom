# Running Atom on Vercel: what the sockets actually do, and what to do instead

Recon + plan. **No production code is changed by this branch.** It exists so the decision is made
against the code rather than against a guess.

Written against `lordbagel42/atom` `main` at `5c4f1af` (2026-12-11). This branch is based on the
fork's `main` (`f29c0e3`), which is 2 commits behind upstream. The two missing commits add
`node.provision` handling to `handlers/ws/ws.go` and the bug-report route; neither changes anything
described here. Read upstream `main` for line-level truth.

---

## 0. Verdict

**The 5-minute kill is not a tuning problem and SSE does not fix it.**

1. `300s` is the **default and the ceiling** for a Vercel Function on every plan. Pro and
   Enterprise can raise a function to 800s (1800s in beta, Node/Bun/Python only); Hobby cannot
   raise it at all. Sources in section 4.
2. **A streamed response does not outlive the function.** Vercel's own wording: max duration
   "includes time spent processing the request and sending the response, **including streamed
   responses**". An SSE endpoint is a streamed response, so it dies at the same 300s.
3. The socket that matters is not the browser's. It is the **device's**, and it is
   **bidirectional with request/response round trips**. SSE is server to client only.
4. The deeper blocker, which the socket question hides: **Atom is one stateful Go process.** The
   event bus that routes "run this function on that device" lives in process memory
   (`eventbus.New()` in `services.New`), the database is a SQLite file, firmware images and UI
   assets live on a local disk, and two scheduled loops run inside the web server process. Vercel
   gives no single process, no affinity, no disk.

**Recommendation: option (c).** Keep the socket layer, and in fact the API, on a long-lived
process. That is what it does today on Fly (`atom-raygen`, one machine, `/data` volume). Use Vercel
for a static/CDN front if you want one. Making Atom genuinely serverless is a multi-week split with
a broker and Postgres, and the first half of that work is worth doing whether or not it ever runs on
Vercel (section 7).

Option (a), moving the **browser console** to SSE and leaving devices on WebSocket, is a good idea
for its own reasons (one client implementation, boring reconnect, works through every proxy). It is
orthogonal to Vercel and I would not sell it as a fix for this. Section 5.

**Update, second pass.** raygen's answer was that serverless is the goal, not a fixed constraint, so
Part II (§11 onwards) takes "it can't be serverless" as a hypothesis and tests it. Short version:
the recon above stands, but I was wrong to conclude that Atom has to stay on one box. **Three of the
four blockers are this implementation assuming one process, not serverless refusing to work.** The one
genuine wall is holding a socket on Vercel Functions past its max duration, and that wall has a door
in it: Cloudflare Durable Objects (hibernating sockets, no duration charge) or an MQTT broker. The
recommendation changes to **architecture B in §12**: device sockets to a Durable Object per device,
API and UI on Vercel, Neon for data, R2 for blobs, and **no firmware change at all** if the socket
hostname stays `atom.raygen.dev`.

---

## 1. What the thing is

| | |
| --- | --- |
| Server | Go 1.27, laravel-for-Go (`go.laravel.com`), Inertia + Svelte 5 frontend |
| Sockets | `GET /api/v1/ws`, one handler, ~25 frame types each way (`docs/protocol.md` is the contract) |
| Streams | `GET /api/v1/events/stream`, SSE, device events only |
| DB | SQLite, `DATABASE_URL=sqlite:...`, local file |
| Blobs | firmware images, UI assets, screen previews on the local disk (`LOCAL_DISK_ROOT=/data/storage`) |
| Ticks | `evaluate-rollouts` every 15s, `deliver-webhooks` every 2s, in process, `When: host.IsServer()` (`bootstrap/app.go`) |
| Deploy today | Fly: `fly.toml`, one machine, `min_machines_running = 1`, `auto_stop_machines = "off"`, entrypoint runs `migrate`, `devices:reset-presence`, then `serve` |
| Clients | C++ firmware SDK (ESP32/ESP8266/Argon/Xenon), TypeScript SDK, CLI, Home Assistant custom component, MCP (no socket, in-process) |

`AGENTS.md` already states the assumption out loud: "the `evaluate-rollouts` tick ... moves running
rollouts forward every 15 seconds, **which relies on Atom running one server process**."

There is no `vercel.json` in the repo, and no project named `atom` on the Vercel team any more, so
whatever was tried is gone. Nothing below assumes its config.

---

## 2. WebSocket inventory

One route, many kinds of client. `routes/api.go`:

```go
connect.Get("/events/stream", eventstream.Show)   // SSE, device events only
connect.Handle("GET /ws", ws.Handler())           // the socket
```

Both are behind `middleware.Connect` + `PermissionDevicesRead`, and accept a bearer token or the
browser's session cookie (the browser path also checks the origin; `handlers/ws/ws.go`, `serveWS`).

### 2.1 Who opens a socket

| # | Client | Where | Opens | Direction | What it carries | Keepalive / lifetime |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | **Firmware** (ESP32, ESP8266, Argon) | `firmware/sdk/src/AtomClient.cpp` `beginCloud()` / `handleWebSocketEvent()` | `wss://host/api/v1/ws` via Arduino `WebSocketsClient` | **bidirectional, request/response** | down: function.call, variable.get, ota.update, ota.apply, ota.data, device.command, device.signal, device.info.request, ledger.sync, time, ui.render/patch/reset/view/asset. up: device.hello, telemetry, publish, variable.set, variable.value, function.result, ota.status, ota.chunk, ledger.get/set, connector.invoke, ui.* | device `ping` every 25s (server tells it `keepalive_s: 25`); server pings any socket quiet for 30s and closes it; **held open for the device's whole uptime** |
| 2 | **Firmware, Zephyr board** (Argon Wi-Fi, Xenon via Thread gateway) | `firmware/atom-nrf/src/atom/ws_uplink.cpp`, `src/ota/ota.cpp` | same URL, hand-rolled RFC 6455 client | bidirectional | same frames; **and the whole firmware image in 4KB `ota.chunk` request/response pairs** | reconnect backoff in `ws_uplink.cpp`; same 25s ping |
| 3 | **Atom Connect gateway** | `handlers/ws/ws.go` `gateway`, `node` | a device socket that also relays up to 64 other devices (`maxNodesPerGateway`) | bidirectional, multiplexed | `node.attach` / `node.detach` / `node.frame` / `node.provision`, with each relayed node's frames wrapped | same as the host device |
| 4 | **Browser console** | `resources/js/lib/ws.ts` `TelemetrySocket`, used by `Dashboard.svelte`, `DeviceShow.svelte`, `FleetShow.svelte`, `RolloutShow.svelte`, `Rollouts.svelte`, `dashboards/sources.svelte.ts` | `/api/v1/ws?team_id=…`, session cookie | **mostly server to client**, small uplink | up: `subscribe` / `unsubscribe` (prefix + fleet), `ping` every 30s, `publish`, `connector.invoke`. down: event, presence, device.update, device.info, ota.status, error | client `ping` 30s; reconnect with backoff up to 15s; page lifetime |
| 5 | **TypeScript SDK** | `packages/sdk/src/client.ts` `subscribe()` / `onPresence()` / `onOtaStatus()` share one socket; `connectDevice()` opens a device-shaped socket; `streamSSE()` uses the SSE route | `/api/v1/ws?token=…` | watcher: server to client. `connectDevice()` (and `atom serial`) is fully bidirectional | as #4, plus device frames for the virtual device | heartbeat frame, reconnect with backoff |
| 6 | **CLI** | `packages/cli/src/commands/core.ts` `runSubCommand` | WS by default, SSE with `--sse` (`atom sub`) | server to client for WS; SSE for `--sse` | device events | Ctrl+C |
| 7 | **Home Assistant** | `integrations/home-assistant/custom_components/atom/hub.py` `_run()` | `wss://…/api/v1/ws`, bearer token | server to client (+ one `subscribe`) | subscribes `atom/device/`, handles presence, device.update, event; reconciles over REST after each connect | `heartbeat=25`, exponential backoff |

### 2.2 The SSE route that already exists

`handlers/eventstream/eventstream.go` registers a team watcher and yields `sub.Events` only. So it
carries **published device events and nothing else**: no presence, no `device.update`, no
`ota.status`, no `device.info`, and no device downlink. It is a read-only event tail, not a
replacement for the socket. `atom sub --sse` is the only thing using it.

### 2.3 Long-poll endpoints that behave like sockets

These are already "hold the connection and wait" HTTP, and they also reach into the hub:

| Route | Wait | Needs the hub |
| --- | --- | --- |
| `GET /api/v1/devices/{device}/screens/{screen}/events` (route timeout 40s) | up to 25s, `actions.ScreenEvents` | **as a wake-up only**: it registers a subscriber and waits on `sub.Events`, but reads the rows from the DB. On another instance it simply never wakes and returns empty at the deadline. |
| `GET /api/v1/devices/{device}/screens/{screen}/preview` | none | no, it renders the stored spec through the wasm preview |
| `GET /d/{slug}/state` (public dashboards) | polled every 3s by `PublicSource` | no, DB read |

---

## 3. Direction: the question that decides whether SSE applies

| Socket | Direction | Verdict on SSE |
| --- | --- | --- |
| Device (1, 2, 3) | **bidirectional, request/response.** The device asks for firmware chunks and waits for the answer; the server asks a device to run a function and waits for `function.result` | SSE is **not applicable** as a drop-in. Server to device is only half of it. |
| Browser console (4) | server to client, plus `subscribe`/`publish`/`connector.invoke` | SSE fits the 95% case; the uplink already has REST equivalents (`POST /api/v1/events`, `POST /operations/{op}/invocations`) |
| SDK watcher / CLI sub / Home Assistant (5, 6, 7) | server to client, one `subscribe` at connect | SSE fits, and a prefix is already a connect-time parameter |

How often data moves:

- device downlink: rare and bursty (a function call when a human taps something, an OTA offer when a
  rollout reaches the device, `ui.*` frames when a screen changes)
- device uplink: telemetry every 5s (`telemetryFlushMs`), variable sync every 5s
  (`variableSyncIntervalMs`), `ping` every 25s, plus `ota.chunk` pairs in a pipelined window of
  4KB reads while a firmware image downloads
- presence: on every device connect and disconnect, which is derived from the socket, not stored
  independently

That asymmetry is the whole story. The browser side is a newspaper. The device side is a phone
line.

---

## 4. What Vercel actually allows

All quotes are from Vercel's docs as of 2026-12-11. I checked these because the answer decides the
whole design.

### 4.1 Function duration

<https://vercel.com/docs/functions/limitations#max-duration>

> "This refers to the longest time a function invocation can run before Vercel terminates it. For
> request handlers, this includes time spent processing the request and sending the response,
> **including streamed responses**."

> "Hobby: 300s default and maximum. Pro and Enterprise: 300s default, 800s maximum, and 1800s
> extended maximum Beta."

<https://vercel.com/docs/functions/configuring-functions/duration>

> "Pro and Enterprise teams can set individual Vercel Functions using supported Node.js, Bun, and
> Python runtime versions to run for up to 30 minutes." (supported: `nodejs22.x`, `nodejs24.x`,
> `nodejs26.x`, Bun 1.x/1.4.x, `python3.12`/`13`/`14`)

So: **300s is the ceiling on Hobby, and the default everywhere.** That is exactly the 5 minutes you
saw. And **SSE is a streamed response, so SSE dies at the same 300s.** The one streaming exception
is the Edge runtime, which must start responding within 25s and can then stream for up to 300s
(also not longer). There is no "keep a response open past maxDuration" escape hatch for Go,
Node, Bun or Python.

### 4.2 WebSockets on Vercel Functions

They exist now (public beta from 2026-06-22, GA 2026-10-20), and this is the important part:

<https://vercel.com/docs/functions/websockets>

> "A single WebSocket connection is pinned to one Vercel Function instance. Messages sent over that
> connection reach the same function instance for the lifetime of the connection."

> "WebSocket connections close when a Vercel Function reaches its maximum duration."

<https://vercel.com/kb/guide/do-vercel-serverless-functions-support-websocket-connections>

> "**Placement**: A new connection can reach any instance, including when a client reconnects."

So Vercel WebSockets are a real option for a *stateless* realtime feature. They are pinned and they
die at maxDuration, which for devices would mean a forced reconnect every 5 to 13 minutes, and,
worse, **a plain HTTP request has no way to reach the instance that holds a given device's
connection.** That second half is what breaks Atom, not the first.

### 4.3 Filesystem

<https://vercel.com/docs/functions/runtimes#file-system-support>

> "Vercel functions have a read-only filesystem with writable `/tmp` scratch space up to 500 MB."
> "Files in `/tmp` belong to a single function instance. Other instances can't read them, and they
> don't persist after the instance stops."

No persistent volume is offered for Functions. That rules out the SQLite file and the `/data/storage`
directory as they are.

### 4.4 Go specifically

<https://vercel.com/docs/functions/runtimes/go>

> "The Go runtime is available in Beta on all plans. Use the Go runtime to deploy a Go HTTP server on
> Vercel." ... "Your server must listen on the PORT environment variable."

Go does **not** appear in the extended-duration (1800s) list, and the docs say nothing about SSE or
streaming for Go. The general max-duration table is titled "Node.js, Bun, and Python runtimes". So
even the 800s GA ceiling is not documented as available to a Go function. Do not build on it.

---

## 5. The three options, judged against the code

### (a) SSE for server to client, POST for uplink, devices stay on WS via a relay

What this actually buys: you can delete `resources/js/lib/ws.ts`, extend
`handlers/eventstream` to carry presence/`device.update`/`ota.status`/`device.info`, and the console,
the SDK watcher, the CLI and the Home Assistant integration all get a transport with boring
reconnect semantics. `EventSource` cannot set headers, so auth is the cookie or a query token, which
is exactly what `streamSSE()` already does with `fetch`.

What it does not buy: **anything about Vercel.** The stream endpoint has to live wherever the hub
lives. If the hub is on Vercel, the SSE stream is still cut at 300s and still cannot see the
instance holding a device. If the hub is off Vercel, you have not moved Atom to Vercel, you have
moved a browser transport.

Cost: small and safe. One endpoint, one client class, no firmware change, no protocol change.
Worth doing on its own merits. Not a Vercel migration.

### (b) SSE everywhere, including devices

This means: device opens `GET /api/v1/events/stream?token=…`, server pushes frames down it, device
sends every frame back as its own HTTP `POST`. What it costs, from the code:

- **Three firmware WebSocket clients to replace** with an SSE client plus an HTTP client:
  `firmware/sdk/src/AtomClient.cpp` (Arduino `WebSocketsClient`, ESP32 + ESP8266 + Argon),
  `firmware/atom-nrf/src/atom/ws_uplink.cpp` (hand-rolled RFC 6455 over Zephyr, Argon and Xenon),
  plus the Thread relay path where a Xenon's frames are wrapped and sent by the gateway.
  `AtomClient::handleWebSocketEvent` is the whole state machine; it goes away.
- **Request/response over two connections.** `ota.chunk`/`ota.data` is a 4KB pipelined read of a
  whole flash image (`firmware/atom-nrf/src/ota/ota.cpp`, `kWindow * kChunk` requests in flight,
  `requested = written` to resume). As POST plus SSE that is thousands of HTTPS requests per OTA,
  each with TLS setup on an ESP8266 that already shares ~40KB of heap with its TLS session.
  `variable.get`/`variable.value`, `function.call`/`function.result`,
  `device.command`/`device.command.result`, `ledger.get`/`ledger.sync` and `connector.invoke`/
  `connector.result` all become correlated pairs across two transports, with no ordering guarantee
  between the SSE stream and the POST responses.
- **A broker anyway.** Every POST can land on a different instance, so the SSE stream (pinned to
  instance A) has to receive events published by a POST handled on instance B. That is Redis/NATS
  regardless of which transport the device uses.
- **The 300s cap remains.** Each SSE stream still dies every 5 minutes. The device reconnects 288
  times a day, and each reconnect is a `device.hello`, a `setReconnectInterval` reset, a presence
  flip.
- **Power.** Devices hold this socket through light sleep and report `device.goodbye` on planned
  disconnects (`AtomClient::sleep`). A permanent HTTPS POST cadence is worse for battery than one
  idle socket with a 25s ping.

Cost: weeks, plus a firmware release across three board families, and the result is strictly less
reliable than what exists. **Do not do this.** Embedded devices hold long-lived connections on
purpose; that is not a bug to be migrated away from.

### (c) Do not run the socket layer on Vercel

This is the answer. And the honest version is bigger than the socket:

**The socket is not a view, it is the control channel.** Every device action is a push down that
socket with a reply back up it. The HTTP API is a *client* of the socket layer, in the same process:

| HTTP route | Handler | Needs the in-process hub |
| --- | --- | --- |
| `POST /devices/{device}/functions/{name}` | `handlers/devicefunctions` | `bus.CallFunction`, blocks up to 10s (60s max) for `function.result` |
| `GET /devices/{device}/screens`, `.../screens/{screen}` | `handlers/devicescreens` | `bus.IsDeviceOnline` |
| `PUT/PATCH/DELETE /devices/{device}/screens/{screen}` | `handlers/devicescreens` | `bus.Request` (5s round trip) |
| `POST /devices/{device}/info` | `handlers/deviceinfo` | `bus.RequestInfo` |
| `PUT /devices/{device}/signal` | `handlers/devicesignals` | `bus.SendToDevice` |
| `POST /devices/{device}/ota`, `POST /ota/{id}/apply`, fleet OTA, rollouts | `actions` | `bus.SendOTAUpdate`, `SendOTAApply` |
| `POST /api/v1/events` | `deviceevents` | `bus.Publish` (live subscribers) |
| `POST /d/{slug}/actions` (`atom.callFunction`) | `publisheddashboardactions` | `bus.CallFunction` |
| `evaluate-rollouts` tick | `actions/rollouts.go` | `bus.CallFunction` (15s), `bus.IsDeviceOnline` for `stayed_up` |
| `POST /mcp` (every device tool) | `handlers/mcp` | runs the API handler in process via `services.App`, so all of the above |

On Vercel, each of those requests lands on an arbitrary instance. The device's socket is pinned to
one instance. So `CallFunction` on the wrong instance finds `len(h.deviceConns[id]) == 0`, returns
`ErrDeviceOffline`, and `POST /devices/1/functions/selftest` answers **503 "device is offline"**
while the device is sitting there online. Intermittently, depending on which instance the request
hit. That is the failure mode, and no transport change fixes it.

Three more things that break independently of sockets:

1. **`devices:reset-presence`** runs in `docker-entrypoint.sh` on every boot and marks **every**
   device offline. On Vercel every cold start does that to the whole fleet.
2. **Ticks.** `evaluate-rollouts` (15s) and `deliver-webhooks` (2s) run inside the server process.
   Many instances means many copies racing: duplicate rollout evaluation, duplicate webhook
   delivery attempts.
3. **Storage.** SQLite on a read-only filesystem, firmware blobs and UI assets on a volume that does
   not exist, `/tmp` at 500MB per instance and gone when the instance stops.

---

## 6. What to do, concretely

### C1. Immediate (do this unless you want the rewrite)

Keep Atom where it is: **one long-lived process** (`atom-raygen` on Fly, or a Satellite if you want
it in the homelab). If you want Vercel involved, put the **built static frontend** there and leave
the Go server alone. That is a real, boring win (CDN, previews, no origin for static bytes) and it
costs nothing architecturally.

Do not move `GET /api/v1/ws`, `GET /api/v1/events/stream`, the ticks, the SQLite file, or anything
that calls `services.From(ctx).Bus` to Vercel.

### C2. If "Atom on Vercel" is a goal in itself, this is the shape of it

Prerequisites, in dependency order. Each is independently useful:

1. **`eventbus.Hub` becomes an interface** with the in-memory implementation as the default. Every
   call site already goes through `services.From(ctx).Bus`, so this is a small, mechanical change
   (`services/services.go`, `eventbus/hub.go`). Nothing else in the plan is safe until this exists.
2. **Blobs move to object storage** (R2/S3) instead of `LOCAL_DISK_ROOT`: firmware images
   (`actions/releases`, `handlers/releasebinaries`, OTA chunk reads), UI assets, screen previews.
   This is required for C1's robustness too, since the Fly volume is a single point of failure.
3. **SQLite to Postgres** (or Turso/libSQL if you want to keep the file-shaped API). Migrations
   already go through the framework; the AGENTS.md note about `/data/database.sqlite` and foreign
   keys shows how much of the app's correctness sits on that file today.
4. **Ticks out of the web process**: `evaluate-rollouts` and `deliver-webhooks` become a queue job
   on a schedule (the framework has `QUEUE_CONNECTION=database` in `.env.example`) instead of
   `laravel.Tick` with `host.IsServer()`.
5. **`devices:reset-presence` becomes presence reconciliation** (mark offline only devices whose
   last_seen_at is older than the socket idle window), so it is safe to run anywhere, any number of
   times. This is needed even without Vercel: today, two Fly machines would fight over it.
6. **A broker for the hub**: Redis pub/sub or NATS. Fan-out is easy. The hard part is the two
   request/response primitives, `Hub.CallFunction` and `Hub.Request`, which need a correlation
   channel so an API instance can ask "whichever realtime instance holds device 7" to run something
   and get the answer back. That is an RPC over the broker keyed by device id, with the reply
   timeout preserved (10s default, 60s cap).
7. **Presence moves from memory to the broker**, because `IsDeviceOnline` and the `stayed_up`
   rollout check read `h.deviceConns` today.
8. **Then split**: Vercel runs the Inertia pages + the stateless REST handlers; a small "realtime"
   service (the same binary with a flag) holds `/api/v1/ws` on a machine that can hold connections,
   which is the same box it runs on today. The MCP endpoint goes with the API, but its device tools
   now take the RPC hop.

Realistic size: 6 to 10 focused days for someone who knows the codebase, and it needs test coverage
the repo already has (there are ~20 feature test files, including `ws_test.go`,
`atom_connect_test.go`, `fleets_test.go`, `ota_test.go` that dial real sockets against a test
server). The risk is not the code volume, it is the two request/response primitives, which are where
"distributed system" quietly happens.

You would do all of that to get: the web UI on Vercel's CDN. Which C1 gets you by deploying
`public/` there.

---

## 7. File-level pointers

If C2 is ever chosen, these are the exact places:

| Concern | Files |
| --- | --- |
| Hub interface + broker impl | `eventbus/hub.go` (`Hub`, `Subscriber`, `Register`, `Unregister`, `Publish`, `BroadcastPresence`, `BroadcastInfo`, `BroadcastDeviceUpdate`, `BroadcastOTAStatus`, `SendOTAUpdate`, `SendOTAApply`, `SendToDevice`, `RequestInfo`, `Request`, `CallFunction`, `IsDeviceOnline`, `DisconnectDevice`) |
| Wiring | `services/services.go` (`New`: `Bus: eventbus.New()`), `bootstrap/app.go` (`Ticks`) |
| Socket handler | `handlers/ws/ws.go` (`serveWS`, `writeLoop`, `keepAlive`, `gateway`, `node`, `traceFrame`) |
| SSE handler | `handlers/eventstream/eventstream.go` |
| Presence | `handlers/ws/ws.go` `markDeviceOnline`, `commands/reset_presence.go`, `actions/webhooks.go` `NotifyPresence` (30s `offlineGrace`) |
| Device control | `handlers/devicefunctions`, `handlers/devicescreens`, `handlers/deviceinfo`, `handlers/devicesignals`, `handlers/deviceota`, `handlers/otaapplications`, `handlers/publisheddashboardactions` |
| Rollouts | `actions/rollouts.go` (`evaluate-rollouts`, `stayed_up`, `CallFunction`) |
| Blobs | `bootstrap/app.go` `configure` (`Filesystems.Disks["local"]`), `handlers/releases`, `handlers/releasebinaries`, `handlers/uiassets`, `actions/screens.go` (previews), `handlers/screenpreviews` |
| Migrations / DB | `database/migrations`, `database/schema`, `.env.example` (`DATABASE_URL`) |
| Browser client | `resources/js/lib/ws.ts` (`TelemetrySocket`), 5 pages + `resources/js/dashboards/sources.svelte.ts` |
| SDK | `packages/sdk/src/client.ts` (`subscribe`, `connectDevice`, `streamSSE`, `buildWebSocketUrl`), `packages/sdk/src/sse.ts` |
| CLI | `packages/cli/src/commands/core.ts` (`runSubCommand`, `--sse`), `packages/cli/src/commands/serial.ts` |
| HA integration | `integrations/home-assistant/custom_components/atom/hub.py` (`_run`, `handle`) |
| Contract | `docs/protocol.md`, `docs/ui.md` |

---

## 8. Chunked implementation list

Ordered so each chunk ships and is verified on its own, and so an abandoned attempt leaves the repo
better than it started.

**Chunk 0 (half a day, no behaviour change).** Write down the numbers you would need to judge any
future split: peak concurrent sockets, reconnects per device per day, function calls per day,
`ota.chunk` frames per OTA, events rows per day. A small counter in `markDeviceOnline` plus the
existing events table answers all of it. Without this, C2 is unmeasurable.

**Chunk 1 (1 day).** Introduce `eventbus.Bus` as an interface (`Register`, `Unregister`, `Subscribe`,
`Unsubscribe`, `Publish`, `Broadcast*`, `Send*`, `Request`, `CallFunction`, `IsDeviceOnline`,
`DisconnectDevice`); move the current `Hub` behind it unchanged. `services.Services.Bus` becomes the
interface. `go test ./...` must stay green.

**Chunk 2 (1 to 2 days).** Presence reconciliation instead of `devices:reset-presence`; delete the
entrypoint call. Verify: restart the Fly machine with devices online and confirm no `atom/status`
flap storm. This is the one prerequisite that pays off immediately.

**Chunk 3 (2 to 3 days).** Firmware binaries and UI assets to object storage behind the existing
`Filesystems` config; `handlers/releasebinaries` and `actions.ReadOTAChunk` read through a mounted
disk or the object client. Verify an Argon OTA end to end (`ota.chunk` path), because that path reads
blobs and streams them down the socket.

**Chunk 4 (2 to 4 days).** SQLite to Postgres behind `DATABASE_URL`; run the existing feature tests
against it; keep SQLite for local dev if it helps. This is where surprises live (`pragma
foreign_key_check`, the migrations that assume one writer).

**Chunk 5 (1 day).** Ticks become a queue-dispatched job on a schedule, with a lock so two runners
cannot evaluate the same rollout wave. Verify: `evaluate-rollouts` does not double-advance a wave.

**Chunk 6 (3 to 5 days).** Broker behind the `eventbus.Bus` interface: fan-out first (events,
presence, `device.update`, `ota.status`, `info`), then `CallFunction`/`Request` as an RPC keyed by
device id with the existing timeouts. Test with two processes: dial the device socket on process A,
call `POST /devices/{d}/functions/{f}` against process B. That test is the whole point of Chunk 6.

**Chunk 7 (1 to 2 days).** Two run modes from one binary (`--realtime` holds sockets and the
broker; the API does not), plus `vercel.json` for the web tier if you still want it.

**Chunk 8.** Cutover behind a flag with the Fly deploy as the rollback, and keep the Fly app running
until the Vercel tier has served a full rollout.

**Chunk 9 (optional, orthogonal).** SSE for the browser console: extend `handlers/eventstream` with
an `event:` per frame kind, replace `TelemetrySocket` with an `EventSource`, keep
`POST /api/v1/events` for `publish`. Do this whenever; it does not depend on any of the above.

---

## 9. Costs and risks

| Option | Effort | Risk | Gets you on Vercel |
| --- | --- | --- | --- |
| C1 (stay put, static front on Vercel) | hours | none | the frontend only, which is the part that belongs there |
| (a) SSE for browsers only | 1 to 2 days | low, reversible, firmware untouched | no |
| (b) SSE everywhere | weeks + firmware release across 3 board families | high: OTA over POSTs, request/response correlation, worse battery, still needs a broker and still dies at 300s | yes, badly |
| C2 (real split) | 6 to 10 days | medium: RPC is where distributed bugs live; DB migration is the unknown | yes, properly |

Two specific risks worth naming:

- **A 300s socket lifetime is not just a reconnect.** Devices already reconnect fast
  (`setReconnectInterval(5000)` in `AtomClient`, backoff in `ws_uplink.cpp`), and OTA resumes from
  `written` after a drop, so nothing visibly dies. What silently degrades is presence: every
  connect/disconnect writes `online`/`last_seen_at`, publishes `atom/status`, and broadcasts
  presence to every watcher, at 288 times a day per device. `online` stops meaning anything, and
  OTA rollouts that wait on `stayed_up` soak checks are measuring the socket, not the device.
- **Pinning means "device offline" becomes a routing accident.** `ErrDeviceOffline` would be
  returned for a device that is online but whose socket lives on a different instance. Any client
  that treats that as "device is asleep" (the HA integration surfaces it as an error, the dashboards
  show it) would be showing a lie.

> The table above costs the options **as framed in Part I** (stay put, browsers on SSE, devices on SSE,
> or a full split). Part II replaces it with three architectures that assume you *do* want to leave the
> single process, and re-costs them in §12.

---

## 10. What I did not verify in Part I

- I did not build or run anything: this sandbox has no Go toolchain and the repo needs Go 1.27 +
  Bun to build. Everything above is read from the source, not from execution.
- I did not reproduce your Vercel deploy. There is no `vercel.json` in the repo and no Vercel
  project named `atom` on the team now, so I have no logs of the 5-minute kill. The 300s figure
  matches the documented default on every plan.
- Vercel's Go runtime is Beta and its docs do not state a duration limit or streaming support for Go
  at all. I am reporting that as "undocumented", not as "no limit". If Go ever gets the 800s or
  1800s ceiling, SSE for the **browser** becomes more comfortable; it still does not help the
  device side.
- The framework (`go.laravel.com`) is a module, not vendored here, so I could not read how
  `web.EventStream` flushes or how `serve` schedules `Ticks`. The call sites are clear; the
  internals are not verified.

---

# Part II: can it be serverless?

raygen's answer to Part I: *"i like it being serverless i want to see if this can be reworked to a
serverless architecture."* So Part I's conclusion is a hypothesis now, not a verdict. It said "this
constrains the current design", and that is what I am re-examining, blocker by blocker, against
current platform facts.

## 11. Each blocker: a wall, or this implementation?

The distinction that matters is **"no serverless platform can do this"** versus **"this code assumed
one process"**. Only one of them is a wall.

| # | Blocker (from Part I) | Wall or debt? | Serverless-shaped answer |
| --- | --- | --- | --- |
| 1 | The event bus is in process memory (`eventbus.New()`), so `CallFunction`/`Request`/`Publish` only see sockets in the same process | **Debt.** A broker solves it. Note Vercel itself offers no pub/sub, so this means a third party: a Durable Object grid, Upstash Redis, or Vercel Queues for the queue-shaped half | Broker fan-out keyed by device id, plus a reply channel for the two request/response primitives (`CallFunction`, `Request`) |
| 2 | A device socket must stay open indefinitely to receive `function.call`, `ota.update`, `device.command`, `ui.*` | **Wall, on Vercel Functions specifically.** Every invocation ends at max duration (300s Hobby, 800s Pro GA), and Container Runtime inherits the same limits. It is not a wall for serverless generally | A hibernating WebSocket (Cloudflare DO) or an MQTT session on a managed broker. Both keep the connection alive without paying for an idle process |
| 3 | A plain HTTP request has to reach the instance that holds a given device's socket | **Wall on Vercel** (connections are pinned, placement is arbitrary, no routing key, no shared memory). Not a wall in general | Make the socket holder **addressable**: a DO has a stable id, an MQTT topic is addressable. Then nothing needs affinity; `POST /devices/7/functions/x` looks up "the thing that holds device 7" and asks it |
| 4 | SQLite on a local file | **Debt** | Neon (Postgres, `pgx`, free tier scales to zero) or Turso (libSQL over HTTP, pure-Go driver). Both real; see numbers below |
| 5 | Firmware images and UI assets on the `/data` volume | **Debt** | R2 or Vercel Blob behind signed URLs; OTA chunk reads become range reads on an object |
| 6 | `evaluate-rollouts` (15s) and `deliver-webhooks` (2s) run as in-process ticks | **Debt**, with one trap: Vercel Cron on Hobby is **once per day only**. Pro is per-minute | Cloudflare Cron Triggers, a queue with a delay, a DO alarm, or a self-rescheduling Vercel Queue message |
| 7 | `devices:reset-presence` marks every device offline on boot | **Debt**, and already a latent bug (a second Fly machine would fight the first) | Presence = "a socket is attached" (DO) or "last heartbeat within N" (TTL key). Nothing to reset at boot |
| 8 | The Go runtime's support for streaming and for connection upgrades on Vercel is undocumented | **Unknown.** This is the one item I could not settle by reading docs | Test it in an afternoon (§12, architecture A) rather than assume either way |

One piece of evidence on #8 worth knowing before betting on Go-on-Vercel: in 2025 a Vercel staff
answer to a Go SSE question was that the Go runtime's `ResponseWriter` does not implement
`http.Flusher` and "you need to use `python` or `node` runtime to use streaming"
(`community.vercel.com/t/support-for-http-flusher-in-vercels-serverless-environment/6867`). That is
a year old and predates the WebSocket GA, and I could not find a newer statement either way. Note
what it implies: if Go cannot flush on Vercel, then **architecture A is dead for Go and would need a
Node/TS socket edge anyway**, which makes architecture B's TS socket layer no longer a downside but
the same amount of TS work in a better place.

The other honest correction to Part I: **Vercel Container Runtime is not a way around the duration
cap.** <https://vercel.com/docs/functions/runtimes/container> says container functions "scale up and
down automatically based on demand", they "will automatically scale down" after 5 minutes without
traffic, and the same limits page applies. A container is a way to bring a Dockerfile, not a way to
hold a socket. Good to know, because "just run the Go binary in a container on Vercel" was the
obvious-looking escape and it is not one.

## 12. Three target architectures

### A. All on Vercel: sockets as Functions, Redis for state

| Piece | Where |
| --- | --- |
| UI + API + MCP | Vercel Functions (Go) |
| Device socket | **Vercel Function** accepting the upgrade; pinned, dies at maxDuration, device reconnects |
| Fan-out, presence, reply keys | Upstash Redis (or Vercel Queues) |
| DB | Neon Postgres |
| Blobs | Vercel Blob or R2 signed URLs |
| Ticks | Vercel Cron (Pro: per-minute; Hobby: once a day, so no) |

How a device function call works: the API writes a `pending_calls` key, RPCs "whoever holds device 7"
(it cannot, so it publishes to a Redis channel), the socket-holding function picks it up **by polling
that channel/key**, writes the frame, the device answers, the answer is written back to the key, and
the waiting HTTP request polls it. Two problems, both arithmetic rather than taste:

- **The socket holder has to poll on Vercel**, because a function cannot subscribe. At 200ms that is
  432,000 reads a day per device, or **12.96M a month, about $25.90 per device per month** at
  Upstash's $0.20/100K. At a 2s poll it is $2.60/device/month and up to 2s of added latency. This is
  the cost of "no broker holding the connection".
- **Telemetry becomes an invocation.** A device flushes every 5s (`telemetryFlushMs`), so 17,280
  invocations a day per device, 518K a month per device. Four devices is 2.07M invocations, over
  Hobby's included 1M. Pro meters it.

Plus the product effect from Part I §9: 288 reconnects per device per day, with presence flapping
around each one. Survivable (the firmware already resumes and reconnects), visible, and it makes
`stayed_up` rollout checks and `online` mean something slightly different.

Cost: Vercel Pro (already paid) + Redis $0 to $26+/month depending on the poll interval. Build cost:
medium, because almost all the Go survives and only the hub's addressing changes. **This is the
architecture to prototype if you want to know whether Go-on-Vercel is viable at all**, and the
prototype is one afternoon: a 40-line Go WS echo (§16).

### B. Cloudflare data plane, Vercel control plane (recommended)

| Piece | Where |
| --- | --- |
| UI + Inertia pages + REST API + MCP | **Vercel** Functions (Go stays Go) |
| Device socket | **Cloudflare Durable Object, one per device**, WebSocket Hibernation API |
| Device frame business logic | Still Go on Vercel, called from the DO over HTTP |
| Downlink (function.call, ota.update, device.command, ui.*) | Vercel -> DO RPC: the DO id *is* the device id, so the API addresses the socket directly |
| Presence | DO storage: "which sockets are attached to this device", plus a `last_seen` timestamp |
| DB | **Neon** Postgres (or Turso). Read from both Cloudflare and Vercel |
| Firmware images, UI assets | **R2** with signed URLs; the DO serves `ota.chunk` as byte ranges on an R2 object |
| Ticks | Cloudflare Cron Triggers, or a DO alarm, or Vercel Queues |
| Browser realtime | The same DOs, or SSE from Vercel once devices are off the critical path |

Why this is the one I would build:

- **Zero firmware delta, if you keep the hostname.** Devices connect to `wss://atom.raygen.dev/api/v1/ws`
  today. Put `atom.raygen.dev` behind Cloudflare (you already run 8 zones there), route
  `/api/v1/ws*` to the Worker/DO and everything else to Vercel or Fly. Same URL, same path, same
  frames, same auth token. Nothing in `firmware/` changes and no deployed device needs a reflash.
  The one thing to verify before cutover: the Argon and Xenon pin **ISRG Root X2**
  (`firmware/atom-nrf/src/atom/ca_certs.h`, loaded in `ws_uplink.cpp` `tls_credential_add`), so the
  new edge cert must chain to Let's Encrypt; the ESP32/ESP8266 path calls `setInsecure()` and does
  not check at all.
- **Hibernation is the feature that makes this cheap.** A DO WebSocket stays connected while the
  object sleeps: "During hibernation: WebSocket clients remain connected to the Cloudflare network;
  In-memory state is reset", and "Durable Objects that are idle and eligible for hibernation are not
  billed for duration". An idle device costs requests, not time. Free-tier numbers are 100,000
  requests/day and 13,000 GB-s/day of duration; paid is 1M requests/month then $0.15/M, 400,000 GB-s
  then $12.50/M GB-s, with incoming WS messages counted at 20:1 and **outgoing WS messages free**.
- **No polling and no affinity problem**, because the socket holder has an id you can address.
- The API stays Go. All tenancy, auth, OTA bookkeeping, webhooks, dashboards and MCP stay as they
  are; only the hub's two request/response primitives get re-plumbed.

What it costs to build: the socket protocol layer (`handlers/ws/ws.go`: accept, hello, frame switch,
write loop, keepalive, gateway) becomes TypeScript inside a DO, roughly 600 to 900 lines. That is the
whole rewrite. Constraints it must live inside, all documented: hibernation requires the hibernation
API and forbids `setInterval`/`setTimeout` (use alarms), hibernation only works when the object is the
WebSocket **server**, per-connection attachments are capped at 16,384 bytes, messages at 32 MiB, and
CPU is 30s per invocation by default. Since a message resets the CPU budget and each event is tiny,
that is not a constraint in practice. Go cannot host a DO: Cloudflare lists first-class support for
JS/TS, Python and Rust, with Go only through Wasm, so this file is TS.

### C. MQTT: devices stop speaking WebSocket

| Piece | Where |
| --- | --- |
| Devices | MQTT over TLS to **EMQX Cloud Serverless** (or AWS IoT Core) |
| Request/response | topics: `atom/dev/<id>/down/...`, `atom/dev/<id>/up/...`, correlation id in the payload |
| API | Vercel Functions; publish via the broker's HTTP API, receive via EMQX rule actions POSTing to Vercel (or MQTT-over-WS with a 300s reconnect) |
| Everything else | same as B (Neon, R2, cron) |

This is the standard answer for an IoT cloud and the most "serverless" of the three: no connection
lives anywhere you own. EMQX Serverless gives **1M session minutes a month free**, which their own
page describes as "enough to keep 23 devices online 24x7 for 30 days"; beyond that $2.00 per million
session minutes, 1 GB traffic free, max 1000 connections, 1 MB messages, MQTT over TLS and secure
WebSockets. Two things to know before choosing it: the free plan has **no durable session** (offline
messages are dropped, so anything that must not be lost needs an app-level mechanism, which Atom
partly has in ledgers), and deployments are stopped after 30 inactive days. Also: **do not plan on
HiveMQ Cloud Serverless**, it is retired on 2026-12-31, which is three weeks away.

The cost is firmware. See §13.

### Where each piece lives, side by side

| Piece | Today (Fly) | A (all Vercel) | B (CF + Vercel) | C (MQTT) |
| --- | --- | --- | --- | --- |
| Device socket | Go process | Vercel Function, 300s | DO per device, hibernating | EMQX session |
| Reconnect every | deploy/restart | ~5 min (hard) | never (hibernates) | broker-managed |
| Addressing a device | in-process map | poll a key | DO id | topic |
| Bus | in memory | Redis | DO + Redis for browser fan-out | broker |
| DB | SQLite file | Neon | Neon | Neon |
| Blobs | Fly volume | Blob/R2 | R2 | R2 |
| Ticks | in process | Vercel Cron (Pro+) | CF Cron / DO alarm | CF Cron |
| Firmware change | none | **none** | **none** | **all 3 clients, reflash** |
| Go survives | 100% | ~95% | ~85% (socket layer is TS) | ~90% |
| Marginal cost at 4 devices | ~1 small Fly machine | $0 to ~$26/mo + invocations | ~$0 (DO free tier fits) + Vercel | ~$0 (EMQX free tier fits) |

Cost basis for the "$0" cells, so they are checkable rather than optimistic: DO free plan is
100,000 requests/day and 13,000 GB-s/day, and a hibernating socket accrues no duration; Neon free is
100 CU-hours/month with scale-to-zero after 5 minutes of inactivity; R2 free is 10 GB-month with
**$0 egress**; EMQX free is 1M session minutes/month. Four devices fit inside all four free tiers.

## 13. Effort, risk, and what happens to the devices that are already out there

| | A (all Vercel) | B (CF + Vercel) | C (MQTT) |
| --- | --- | --- | --- |
| Go code kept | ~95% | ~85% | ~90% |
| Rewritten | hub becomes Redis-backed; socket handler becomes stateless and poll-driven | `handlers/ws/ws.go` protocol layer in a DO (TS); hub primitives become RPC | socket layer becomes MQTT topics both ends |
| Effort | 6 to 10 days, **blocked on the Go-WS unknown** | 2 to 3 weeks | 3 to 5 weeks, most of it firmware |
| Firmware delta | none | **none** | 3 WS clients replaced, plus reflash of every deployed board |
| Breaks deployed devices? | no | no | **yes**, unless they get reflashed |

On the firmware delta, plainly: **a protocol change does break devices that are already deployed.**
The server URL is stored in NVS on boot after provisioning (`setCloud`, and `defaultServerUrl` is a
compile-time default), so an over-the-air protocol change requires the device to still be reachable
on the old protocol to receive the new firmware. That is doable (OTA moves the image, not the socket
code that fetches it, so you would push an MQTT-speaking image over the WS path first), but it is two
releases per board with a fallback window, across ESP32, ESP8266, Argon and Xenon. For a personal
cloud with four devices that is annoying. For a product it is a migration project. Architecture B
avoids it entirely by not changing the wire protocol at all.

Risk, per architecture:

- **A**: two bets. That Go can accept an upgrade and hold it on Vercel (undocumented, possibly
  blocked: see the `http.Flusher` evidence in §11), and that 288 reconnects a day stay invisible. If
  Go can't, A collapses into B with the TS work in the same place.
- **B**: the socket layer becomes a **second implementation of `docs/protocol.md`**, and the two
  implementations will drift. `ota.chunk`/`ota.data` is the highest-stakes divergence, because a
  subtly wrong chunk sequence can brick a board (the firmware's 3-unconfirmed-boots fallback is the
  safety net, and its tests in `firmware/sdk/test/test_protocol.cpp` are the thing to port first).
  Second wrinkle: the Atom Connect gateway relays up to 64 nodes over one socket, which does not fit
  "one DO per device" as naturally; a gateway DO fanning out to node DOs works but is extra moving
  parts on the newest, least-settled feature (`node.provision` landed in the last two commits).
- **C**: the firmware rewrite, plus a broker that has no durable session and pauses after 30 idle
  days, plus reimplementing request/response correlation on both ends.

## 14. The piece that cannot be serverless

Nothing needs an always-on **box**. What cannot be avoided is an always-on **stateful service**, and
that is a different thing: something must remember which sockets are attached and route a frame to
one of them. The smallest forms that takes, in order of preference:

1. **A Durable Object per device.** No box, hibernates, free tier covers four devices. This is what B
   uses. If you want zero third parties you cannot have this, because it is Cloudflare.
2. **A managed broker** (EMQX, or Redis with pub/sub). No box either, but a vendor, and for MQTT a
   firmware change.
3. **One $5 box for the broker only** (NATS or Mosquitto on a Satellite), if "no third party" is the
   real requirement. Note this is strictly worse than what they run today, because today the same box
   also does the work.

So the honest answer to "is a serverless Atom possible" is **yes**: A, B and C all remove the
always-on Go process. B is the only one that removes it **without** changing the device protocol, and
the only one whose idle cost is essentially zero because hibernation does not bill duration.

## 15. Implementation chunks for B

Each one ships and is verifiable on its own, and the first four are worth doing even if you stop.

**Chunk 1 (1 day, no behaviour change).** `eventbus.Bus` becomes an interface; today's `Hub` becomes
one implementation. Everything already goes through `services.From(ctx).Bus`. This is the seam the
whole rest of the plan needs, and it is also the only way to test two backends side by side.

**Chunk 2 (1 to 2 days).** Presence from heartbeats, not from boot: delete the
`devices:reset-presence` call from `docker-entrypoint.sh`, derive online from `last_seen_at` against
the socket idle window. Verify by restarting the server with devices online and confirming no
`atom/status` storm.

**Chunk 3 (1 to 2 days).** Blobs to R2 behind the existing `Filesystems` config: releases, UI assets,
previews. Verify an Argon OTA end to end, because that path (`ota.chunk`) is the one that reads blobs
while streaming down a socket.

**Chunk 4 (2 to 4 days).** SQLite to Neon behind `DATABASE_URL` with `pgx`. Run the ~20 feature test
files against it. This is the chunk with unknown unknowns; the AGENTS.md note about foreign keys
being off by default is a hint about how much the app leans on the file.

**Chunk 5 (2 to 3 days).** One DO per device, WebSocket only, no protocol yet: accept the upgrade,
validate the token by calling a new `POST /api/v1/ws/authorize` on the Vercel API (keeps tenancy
logic in Go), register in DO storage, hibernate. Prove: a device connects, sits idle 30 minutes, is
still connected, and costs no duration.

**Chunk 6 (4 to 6 days).** Move the frame switch into the DO, in the order that matters least to most:
`ping`/`time.sync`/`keepalive`, then `device.hello`/`telemetry`/`publish`, then `variable.*`, then
`ledger.*`, then `function.*`, then `ota.*`, then `ui.*`, then the gateway's `node.*`. After each
frame type moves, the Go side stops handling it. `docs/protocol.md` is the spec and
`firmware/sdk/test/test_protocol.cpp` is the case list.

**Chunk 7 (2 days).** The two request/response primitives: `CallFunction` and `Request` go from
in-process channels to "RPC to the DO, reply written to a key, HTTP request awaits it". Keep the 10s
default and 60s cap from `handlers/devicefunctions`.

**Chunk 8 (1 to 2 days).** Ticks: `evaluate-rollouts` to a Cloudflare Cron Trigger (or a DO alarm)
calling the Vercel API; `deliver-webhooks` to a Vercel Queue consumer with a lock so two consumers
cannot deliver the same row.

**Chunk 9 (half a day, the actual cutover).** `atom.raygen.dev` behind Cloudflare, `/api/v1/ws*` to
the Worker, the rest to Vercel. Watch devices reconnect into the DO with no firmware change. Keep Fly
as the rollback by flipping the route back.

**Chunk 10 (optional).** SSE for the browser console, now that nothing on the device path cares.

## 16. What I did not verify in Part II

- **Whether Go on Vercel can accept a WebSocket upgrade.** No doc says yes or no. The only Go-specific
  streaming evidence I found is a 2025 community answer saying the Go runtime's `ResponseWriter` has no
  `http.Flusher`; that predates the WebSocket GA. **This is a one-afternoon experiment** and it decides
  architecture A: a 40-line Go file with `websocket.Accept` deployed as one function, connect, hold for
  6 minutes, log the close. Until that runs, treat A as unproven.
- **Durable Object cost at this scale.** The numbers above are from Cloudflare's pricing page, not from
  a bill. I did not deploy a DO and watch duration accrue across hibernation.
- **Cert chains.** Whether `atom.raygen.dev` behind Cloudflare serves a chain the Xenon's pinned ISRG
  Root X2 accepts depends on which CA Cloudflare picks for the certificate. Verify with `openssl
  s_client` against the new edge before cutover, or the Xenons will silently fail to connect (the ESP
  boards call `setInsecure()` and will not care).
- **EMQX Serverless suitability** for the exact frame patterns: 10 publish TPS per client and no
  durable session are the two limits that could bite a chatty device or a mid-download OTA.
- I still have not built or run anything in this repo.
