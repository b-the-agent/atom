package feature_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"app/models"
)

// rig is a live server with one team and an admin token, for tests that need
// real sockets.
type rig struct {
	t     *testing.T
	ctx   context.Context
	srv   *httptest.Server
	team  models.Team
	admin string
	// app is a context for calling the application's actions directly.
	app context.Context
}

func newRig(t *testing.T, env ...string) *rig {
	t.Helper()
	app, srv := startLiveTestServer(t, env...)
	appCtx := app.Context(context.Background())
	team, _ := newTeam(t, appCtx)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)

	return &rig{t: t, ctx: ctx, srv: srv, team: team, admin: newToken(t, appCtx, team, models.TokenScopeAdmin), app: appCtx}
}

func (r *rig) api(method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	var reader *bytes.Reader
	if body != nil {
		encoded, _ := json.Marshal(body)
		reader = bytes.NewReader(encoded)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, _ := http.NewRequestWithContext(r.ctx, method, r.srv.URL+"/api/v1"+path, reader)
	req.Header.Set("Authorization", "Bearer "+r.admin)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)

	return resp.StatusCode, out
}

type rigDevice struct {
	ID    int64
	UID   string
	Token string
	Conn  *websocket.Conn
}

func (r *rig) device(name, fleet string) rigDevice {
	r.t.Helper()
	status, body := r.api(http.MethodPost, "/devices", map[string]any{"name": name, "fleet": fleet})
	if status != http.StatusCreated {
		r.t.Fatalf("create device: %d %v", status, body)
	}
	dev := body["device"].(map[string]any)

	return rigDevice{ID: int64(dev["id"].(float64)), UID: dev["uid"].(string), Token: body["token"].(string)}
}

func (r *rig) dial(token string) *websocket.Conn {
	r.t.Helper()
	wsURL := "ws" + strings.TrimPrefix(r.srv.URL, "http") + "/api/v1/ws?token=" + token
	conn, _, err := websocket.Dial(r.ctx, wsURL, nil)
	if err != nil {
		r.t.Fatalf("dial: %v", err)
	}
	r.t.Cleanup(func() { conn.CloseNow() })

	return conn
}

// connect dials as the device and sends hello once the server has accepted it.
func (r *rig) connect(d *rigDevice, hello map[string]any) wsFrame {
	r.t.Helper()
	d.Conn = r.dial(d.Token)
	connected := readFrameOfType(r.t, r.ctx, d.Conn, "connected")
	hello["type"] = "device.hello"
	r.write(d.Conn, hello)
	r.write(d.Conn, map[string]any{"type": "ping"})
	readFrameOfType(r.t, r.ctx, d.Conn, "pong")

	return connected
}

func (r *rig) write(conn *websocket.Conn, frame map[string]any) {
	r.t.Helper()
	if err := wsjson.Write(r.ctx, conn, frame); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) observer(prefix string) *websocket.Conn {
	r.t.Helper()
	conn := r.dial(r.admin)
	readFrameOfType(r.t, r.ctx, conn, "connected")
	r.write(conn, map[string]any{"type": "subscribe", "prefix": prefix})
	r.write(conn, map[string]any{"type": "ping"})
	readFrameOfType(r.t, r.ctx, conn, "pong")

	return conn
}

func nextEvent(t *testing.T, ctx context.Context, conn *websocket.Conn) map[string]any {
	t.Helper()

	return readFrameOfType(t, ctx, conn, "event")["event"].(map[string]any)
}

func TestDevicesReportThemselvesLikeParticleDevices(t *testing.T) {
	r := newRig(t)
	dev := r.device("sensor", "lab")
	watcher := r.observer("atom/")

	connected := r.connect(&dev, map[string]any{
		"firmware_version":  "1.2.0",
		"functions":         []string{"led", strings.Repeat("f", 65)},
		"variables":         map[string]any{"temp": 21.5},
		"variable_types":    map[string]any{"temp": "double"},
		"system":            map[string]any{"platform": "esp32", "sdk": "1.1.0"},
		"reset_reason":      "panic",
		"reset_reason_data": "hard_fault",
	})
	limits := connected["limits"].(map[string]any)
	if limits["max_event_data"] != float64(16384) || connected["keepalive_s"] != float64(25) {
		t.Fatalf("connected frame lacks limits or keepalive: %v", connected)
	}

	if ev := nextEvent(t, r.ctx, watcher); ev["name"] != "atom/status" || ev["data"] != "online" {
		t.Fatalf("expected atom/status online first, got %v", ev)
	}
	if ev := nextEvent(t, r.ctx, watcher); ev["name"] != "atom/device/last_reset" || ev["data"] != "panic, hard_fault" {
		t.Fatalf("expected last_reset event, got %v", ev)
	}

	_, body := r.api(http.MethodGet, fmt.Sprintf("/devices/%d", dev.ID), nil)
	device := body["device"].(map[string]any)
	if device["last_reset_reason"] != "panic" ||
		device["info"].(map[string]any)["platform"] != "esp32" ||
		device["variable_types"].(map[string]any)["temp"] != "double" {
		t.Fatalf("device did not keep what hello reported: %v", device)
	}
	if fns := device["functions"].([]any); len(fns) != 1 || fns[0] != "led" {
		t.Fatalf("expected the 65-byte function name to be dropped, got %v", fns)
	}

	r.write(dev.Conn, map[string]any{"type": "device.goodbye", "reason": "sleep", "sleep_seconds": 600})
	r.write(dev.Conn, map[string]any{"type": "time.sync", "request_id": "t1"})
	timeFrame := readFrameOfType(t, r.ctx, dev.Conn, "time")
	if timeFrame["request_id"] != "t1" || time.Since(time.UnixMilli(int64(timeFrame["unix_ms"].(float64)))).Abs() > time.Minute {
		t.Fatalf("bad time frame: %v", timeFrame)
	}
	dev.Conn.Close(websocket.StatusNormalClosure, "sleep")
	if ev := nextEvent(t, r.ctx, watcher); ev["name"] != "atom/status" || ev["data"] != "offline" {
		t.Fatalf("expected atom/status offline, got %v", ev)
	}

	_, body = r.api(http.MethodGet, fmt.Sprintf("/devices/%d", dev.ID), nil)
	device = body["device"].(map[string]any)
	if device["last_disconnect_reason"] != "sleep" || device["sleeping_until"] == nil {
		t.Fatalf("goodbye was not recorded: %v", device)
	}

	r.connect(&dev, map[string]any{"firmware_version": "1.2.0"})
	_, body = r.api(http.MethodGet, fmt.Sprintf("/devices/%d", dev.ID), nil)
	if body["device"].(map[string]any)["sleeping_until"] != nil {
		t.Fatal("a device that said hello again is no longer asleep")
	}
}

func TestVariablesAreReadFromTheDeviceItself(t *testing.T) {
	r := newRig(t)
	dev := r.device("meter", "lab")
	r.connect(&dev, map[string]any{"variables": map[string]any{"count": 1}})

	go func() {
		get := readFrameOfType(t, r.ctx, dev.Conn, "variable.get")
		// A reply with another request's id must not resolve this read.
		_ = wsjson.Write(r.ctx, dev.Conn, map[string]any{"type": "variable.value", "request_id": "req_other", "key": "count", "value": 99})
		_ = wsjson.Write(r.ctx, dev.Conn, map[string]any{"type": "variable.value", "request_id": get["request_id"], "key": get["key"], "value": 42})
	}()

	status, body := r.api(http.MethodGet, fmt.Sprintf("/devices/%d/variables/count", dev.ID), nil)
	if status != http.StatusOK || body["value"] != float64(42) || body["cached"] != false {
		t.Fatalf("expected the live value 42, got %d %v", status, body)
	}

	dev.Conn.Close(websocket.StatusNormalClosure, "")
	waitOffline(t, r, dev.ID)
	status, body = r.api(http.MethodGet, fmt.Sprintf("/devices/%d/variables/count", dev.ID), nil)
	if status != http.StatusOK || body["value"] != float64(42) || body["cached"] != true {
		t.Fatalf("expected the stored value once offline, got %d %v", status, body)
	}
	if status, _ := r.api(http.MethodGet, fmt.Sprintf("/devices/%d/variables/missing", dev.ID), nil); status != http.StatusNotFound {
		t.Fatalf("expected 404 for an unknown variable, got %d", status)
	}
}

func waitOffline(t *testing.T, r *rig, deviceID int64) {
	t.Helper()
	for range 100 {
		_, body := r.api(http.MethodGet, fmt.Sprintf("/devices/%d", deviceID), nil)
		if body["device"].(map[string]any)["online"] == false {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("device never went offline")
}

func TestDevicePublishesFollowParticlesLimits(t *testing.T) {
	r := newRig(t)
	dev := r.device("chatty", "lab")
	r.connect(&dev, map[string]any{})

	ack := func(frame map[string]any) wsFrame {
		t.Helper()
		frame["type"] = "publish"
		r.write(dev.Conn, frame)

		return readFrameOfType(t, r.ctx, dev.Conn, "publish.ack")
	}

	if a := ack(map[string]any{"name": "atom/status", "data": "online", "ack_id": "a0"}); a["ok"] != false {
		t.Fatalf("devices must not publish reserved names: %v", a)
	}
	if a := ack(map[string]any{"name": "photo", "data": "not base64!", "content_type": "image/png", "ack_id": "a1"}); a["ok"] != false {
		t.Fatalf("binary data that is not base64 must be rejected: %v", a)
	}

	// The rejected publishes above did not spend the burst of 4.
	for i := range 4 {
		a := ack(map[string]any{"name": "reading", "data": "AAEC", "content_type": "application/octet-stream", "ttl": 30, "ack_id": fmt.Sprint(i)})
		if a["ok"] != true || a["ack_id"] != fmt.Sprint(i) || a["event_id"] == nil {
			t.Fatalf("publish %d within the burst failed: %v", i, a)
		}
	}
	if a := ack(map[string]any{"name": "reading", "data": "x", "ack_id": "over"}); a["ok"] != false || a["error"] != "rate limited" {
		t.Fatalf("the fifth publish in a burst must be rate limited: %v", a)
	}

	_, body := r.api(http.MethodGet, "/events?prefix=reading", nil)
	events := body["events"].([]any)
	if len(events) != 4 {
		t.Fatalf("expected 4 stored events, got %d", len(events))
	}
	first := events[0].(map[string]any)
	if first["content_type"] != "application/octet-stream" || first["ttl_seconds"] != float64(30) {
		t.Fatalf("event lost its content type or ttl: %v", first)
	}

	if status, _ := r.api(http.MethodPost, "/events", map[string]any{"name": strings.Repeat("n", 65)}); status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for a 65-byte event name, got %d", status)
	}
	if status, _ := r.api(http.MethodPost, "/events", map[string]any{"name": "cfg", "data": "{", "content_type": "application/json"}); status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid JSON data, got %d", status)
	}
}

func TestSignalsCommandsAndVitalsReachTheDevice(t *testing.T) {
	r := newRig(t)
	watcher := r.observer("atom/device/diagnostics")
	dev := r.device("blinky", "lab")
	r.connect(&dev, map[string]any{})

	if status, _ := r.api(http.MethodPut, fmt.Sprintf("/devices/%d/signal", dev.ID), map[string]any{"signal": true}); status != http.StatusOK {
		t.Fatalf("signal: %d", status)
	}
	if f := readFrameOfType(t, r.ctx, dev.Conn, "device.signal"); f["signal"] != true {
		t.Fatalf("bad signal frame: %v", f)
	}

	if status, _ := r.api(http.MethodPost, fmt.Sprintf("/devices/%d/commands", dev.ID), map[string]any{"command": "explode"}); status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for an unknown command, got %d", status)
	}
	if status, _ := r.api(http.MethodPost, fmt.Sprintf("/devices/%d/commands", dev.ID), map[string]any{"command": "safe_mode"}); status != http.StatusAccepted {
		t.Fatalf("command: %d", status)
	}
	if f := readFrameOfType(t, r.ctx, dev.Conn, "device.command"); f["command"] != "safe_mode" || f["command_id"] == "" {
		t.Fatalf("bad command frame: %v", f)
	}

	if status, _ := r.api(http.MethodPost, fmt.Sprintf("/devices/%d/vitals", dev.ID), nil); status != http.StatusAccepted {
		t.Fatalf("vitals refresh: %d", status)
	}
	if f := readFrameOfType(t, r.ctx, dev.Conn, "device.command"); f["command"] != "vitals" {
		t.Fatalf("expected a vitals command, got %v", f)
	}
	r.write(dev.Conn, map[string]any{"type": "publish", "name": "x", "data": "1"})
	r.write(dev.Conn, map[string]any{"type": "device.vitals", "vitals": map[string]any{
		"system": map[string]any{"uptime": 42},
	}})

	ev := nextEvent(t, r.ctx, watcher)
	var payload map[string]any
	if err := json.Unmarshal([]byte(ev["data"].(string)), &payload); err != nil || ev["content_type"] != "application/json" {
		t.Fatalf("diagnostics event is not JSON: %v", ev)
	}
	if payload["device"].(map[string]any)["system"].(map[string]any)["uptime"] != float64(42) ||
		payload["service"].(map[string]any)["cloud"].(map[string]any)["publish"].(map[string]any)["sent"] != float64(1) {
		t.Fatalf("unexpected diagnostics payload: %v", payload)
	}

	_, body := r.api(http.MethodGet, fmt.Sprintf("/devices/%d/vitals", dev.ID), nil)
	if vitals := body["vitals"].([]any); len(vitals) != 1 || vitals[0].(map[string]any)["payload"].(map[string]any)["device"] == nil {
		t.Fatalf("expected one stored vitals row, got %v", body)
	}

	dev.Conn.Close(websocket.StatusNormalClosure, "")
	waitOffline(t, r, dev.ID)
	if status, _ := r.api(http.MethodPut, fmt.Sprintf("/devices/%d/signal", dev.ID), map[string]any{"signal": true}); status != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 signalling an offline device, got %d", status)
	}
}

func TestLedgersSyncToTheDevicesInTheirScope(t *testing.T) {
	r := newRig(t)
	inFleet := r.device("lamp-1", "lights")
	otherFleet := r.device("pump-1", "water")
	r.connect(&inFleet, map[string]any{})
	r.connect(&otherFleet, map[string]any{})

	if status, body := r.api(http.MethodPost, "/ledgers", map[string]any{"name": "led-settings", "scope": "fleet", "direction": "cloud_to_device"}); status != http.StatusCreated {
		t.Fatalf("create ledger: %d %v", status, body)
	}
	if status, _ := r.api(http.MethodPost, "/ledgers", map[string]any{"name": "led-settings", "scope": "team", "direction": "cloud_to_device"}); status != http.StatusUnprocessableEntity {
		t.Fatalf("expected a duplicate ledger name to be rejected, got %d", status)
	}

	if status, _ := r.api(http.MethodPut, "/ledgers/led-settings/instances/lights", map[string]any{"data": map[string]any{"color": "red", "level": 3}}); status != http.StatusOK {
		t.Fatalf("set instance: %d", status)
	}
	sync := readFrameOfType(t, r.ctx, inFleet.Conn, "ledger.sync")
	if sync["name"] != "led-settings" || sync["data"].(map[string]any)["color"] != "red" {
		t.Fatalf("bad ledger.sync: %v", sync)
	}

	_, body := r.api(http.MethodPut, "/ledgers/led-settings/instances/lights", map[string]any{"data": map[string]any{"level": 5}, "set_mode": "merge"})
	merged := body["instance"].(map[string]any)["data"].(map[string]any)
	if merged["color"] != "red" || merged["level"] != float64(5) {
		t.Fatalf("merge lost a key: %v", merged)
	}

	// The other fleet's device got nothing: its next frame is the pong for this ping.
	r.write(otherFleet.Conn, map[string]any{"type": "ping"})
	var next wsFrame
	if err := wsjson.Read(r.ctx, otherFleet.Conn, &next); err != nil || next["type"] != "pong" {
		t.Fatalf("a device outside the fleet received %v", next)
	}

	// A device that reconnects is synced after hello.
	inFleet.Conn.Close(websocket.StatusNormalClosure, "")
	inFleet.Conn = r.dial(inFleet.Token)
	r.write(inFleet.Conn, map[string]any{"type": "device.hello"})
	if sync := readFrameOfType(t, r.ctx, inFleet.Conn, "ledger.sync"); sync["data"].(map[string]any)["level"] != float64(5) {
		t.Fatalf("expected the merged ledger after hello, got %v", sync)
	}
}

func TestDevicesWriteTheirOwnDeviceToCloudLedger(t *testing.T) {
	r := newRig(t)
	dev := r.device("probe", "lab")
	r.connect(&dev, map[string]any{})
	r.api(http.MethodPost, "/ledgers", map[string]any{"name": "readings", "scope": "device", "direction": "device_to_cloud"})

	r.write(dev.Conn, map[string]any{"type": "ledger.set", "name": "readings", "data": map[string]any{"temp": 20}, "request_id": "l1"})
	if a := readFrameOfType(t, r.ctx, dev.Conn, "ledger.ack"); a["ok"] != true || a["request_id"] != "l1" {
		t.Fatalf("ledger.set failed: %v", a)
	}
	r.write(dev.Conn, map[string]any{"type": "ledger.set", "name": "readings", "data": "nope", "request_id": "l2"})
	if a := readFrameOfType(t, r.ctx, dev.Conn, "ledger.ack"); a["ok"] != false {
		t.Fatalf("non-object ledger data must be rejected: %v", a)
	}

	status, body := r.api(http.MethodGet, "/ledgers/readings/instances/"+dev.UID, nil)
	inst, _ := body["instance"].(map[string]any)
	if status != http.StatusOK || inst["data"].(map[string]any)["temp"] != float64(20) || inst["updated_by"] != "device:"+dev.UID {
		t.Fatalf("device's ledger write not stored: %d %v", status, body)
	}
	if status, _ := r.api(http.MethodPut, "/ledgers/readings/instances/"+dev.UID, map[string]any{"data": map[string]any{}}); status != http.StatusConflict {
		t.Fatalf("the cloud must not overwrite a device-to-cloud ledger, got %d", status)
	}
}

func TestLedgersStayInsideTheTeam(t *testing.T) {
	app, srv := startLiveTestServer(t)
	ctx := app.Context(context.Background())
	teamA, _ := newTeam(t, ctx)
	teamB, _ := newTeam(t, ctx)
	timeout, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a := &rig{t: t, ctx: timeout, srv: srv, team: teamA, admin: newToken(t, ctx, teamA, models.TokenScopeAdmin)}
	b := &rig{t: t, ctx: timeout, srv: srv, team: teamB, admin: newToken(t, ctx, teamB, models.TokenScopeAdmin)}

	a.api(http.MethodPost, "/ledgers", map[string]any{"name": "secrets", "scope": "team", "direction": "cloud_to_device"})
	a.api(http.MethodPut, "/ledgers/secrets/instances/team", map[string]any{"data": map[string]any{"k": "v"}})
	devB := b.device("intruder", "lab")

	if status, _ := b.api(http.MethodGet, "/ledgers/secrets/instances/team", nil); status != http.StatusNotFound {
		t.Fatalf("team B read team A's ledger: %d", status)
	}
	if status, _ := b.api(http.MethodPut, "/ledgers/secrets/instances/team", map[string]any{"data": map[string]any{}}); status != http.StatusNotFound {
		t.Fatalf("team B wrote team A's ledger: %d", status)
	}

	devB.Conn = b.dial(devB.Token)
	b.write(devB.Conn, map[string]any{"type": "ledger.get", "name": "secrets"})
	if f := readFrameOfType(t, b.ctx, devB.Conn, "error"); f["message"] != "ledger not found" {
		t.Fatalf("team B's device saw team A's ledger: %v", f)
	}
}

func TestDeferredUpdatesWaitForTheDeviceAndForceSkipsTheWait(t *testing.T) {
	r := newRig(t)
	dev := r.device("cautious", "lab")
	r.connect(&dev, map[string]any{"firmware_version": "1.0.0"})
	_, release := uploadRelease(t, r.ctx, r.srv.URL, r.admin, "file", "app.bin", []byte("firmware"), map[string]string{"version": "1.1.0"})

	_, body := r.api(http.MethodPost, fmt.Sprintf("/devices/%d/ota", dev.ID), map[string]any{"release_id": release.Release.ID, "force": true})
	deployment := body["deployment"].(map[string]any)
	if deployment["force"] != true {
		t.Fatalf("deployment lost force: %v", deployment)
	}
	update := readFrameOfType(t, r.ctx, dev.Conn, "ota.update")
	if update["force"] != true {
		t.Fatalf("ota.update lost force: %v", update)
	}

	r.write(dev.Conn, map[string]any{"type": "ota.status", "deployment_id": update["deployment_id"], "status": "deferred"})
	r.write(dev.Conn, map[string]any{"type": "ping"})
	readFrameOfType(t, r.ctx, dev.Conn, "pong")
	_, body = r.api(http.MethodGet, fmt.Sprintf("/devices/%d/ota", dev.ID), nil)
	if status := body["deployments"].([]any)[0].(map[string]any)["status"]; status != models.OTAStatusDeferred {
		t.Fatalf("expected deferred, got %v", status)
	}

	// The device forgets a deferred update when it reboots, so hello offers it again.
	dev.Conn.Close(websocket.StatusNormalClosure, "")
	dev.Conn = r.dial(dev.Token)
	r.write(dev.Conn, map[string]any{"type": "device.hello", "firmware_version": "1.0.0"})
	if again := readFrameOfType(t, r.ctx, dev.Conn, "ota.update"); again["deployment_id"] != update["deployment_id"] {
		t.Fatalf("expected the deferred deployment again, got %v", again)
	}
}

func TestCommandResultsTrackDeferredResets(t *testing.T) {
	r := newRig(t)
	watcher := r.observer("atom/device/command")
	dev := r.device("guarded", "lab")
	r.connect(&dev, map[string]any{})

	command := func(name string) string {
		t.Helper()
		status, body := r.api(http.MethodPost, fmt.Sprintf("/devices/%d/commands", dev.ID), map[string]any{"command": name})
		if status != http.StatusAccepted || body["status"] != "sent" {
			t.Fatalf("command %s: %d %v", name, status, body)
		}
		frame := readFrameOfType(t, r.ctx, dev.Conn, "device.command")
		if frame["command_id"] != body["command_id"] {
			t.Fatalf("device got %v, REST returned %v", frame["command_id"], body["command_id"])
		}

		return body["command_id"].(string)
	}
	result := func(id, name, status string) {
		t.Helper()
		r.write(dev.Conn, map[string]any{"type": "device.command.result", "command_id": id, "command": name, "status": status, "error": "resets are disabled on the device"})
	}
	commands := func() map[string]map[string]any {
		t.Helper()
		_, body := r.api(http.MethodGet, fmt.Sprintf("/devices/%d/commands", dev.ID), nil)
		out := map[string]map[string]any{}
		for _, c := range body["commands"].([]any) {
			c := c.(map[string]any)
			out[c["command_id"].(string)] = c
		}

		return out
	}

	resetID := command("reset")
	result(resetID, "reset", "deferred")
	ev := nextEvent(t, r.ctx, watcher)
	var payload map[string]any
	_ = json.Unmarshal([]byte(ev["data"].(string)), &payload)
	if payload["command_id"] != resetID || payload["status"] != "deferred" || payload["error"] != "resets are disabled on the device" {
		t.Fatalf("expected a deferred command event, got %v", ev)
	}
	if c := commands()[resetID]; c["status"] != "deferred" || c["completed_at"] != nil {
		t.Fatalf("a deferred command is still open: %v", c)
	}

	// The device reboots with a reset reason that shows it ran the reset; its
	// "done" never arrived, but the command closes anyway.
	safeID := command("safe_mode")
	result(safeID, "safe_mode", "deferred")
	nextEvent(t, r.ctx, watcher)
	dev.Conn.Close(websocket.StatusNormalClosure, "")
	r.connect(&dev, map[string]any{"reset_reason": "user"})

	all := commands()
	if all[resetID]["status"] != "done" || all[resetID]["completed_at"] == nil {
		t.Fatalf("the reset the device ran should be done: %v", all[resetID])
	}
	if all[safeID]["status"] != "failed" {
		t.Fatalf("the safe mode request died with the old boot and should fail: %v", all[safeID])
	}

	// A late reply cannot reopen a finished command.
	result(resetID, "reset", "deferred")
	r.write(dev.Conn, map[string]any{"type": "ping"})
	readFrameOfType(t, r.ctx, dev.Conn, "pong")
	if c := commands()[resetID]; c["status"] != "done" {
		t.Fatalf("a late reply reopened a finished command: %v", c)
	}

	r.write(dev.Conn, map[string]any{"type": "device.command.result", "command_id": resetID, "status": "exploded"})
	if f := readFrameOfType(t, r.ctx, dev.Conn, "error"); f["message"] != "failed to record command result" {
		t.Fatalf("expected an invalid status to be rejected, got %v", f)
	}
}
