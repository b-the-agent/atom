package feature_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
)

type wsFrame map[string]any

func readFrameOfType(t *testing.T, ctx context.Context, conn *websocket.Conn, wantType string) wsFrame {
	t.Helper()
	for {
		var frame wsFrame
		if err := wsjson.Read(ctx, conn, &frame); err != nil {
			t.Fatalf("reading frame %q: %v", wantType, err)
		}
		if frame["type"] == wantType {
			return frame
		}
	}
}

func TestWebSocketPubSubPresenceAndFunctions(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())

	team, _ := newTeam(t, appCtx)
	adminToken := newToken(t, appCtx, team, models.TokenScopeAdmin)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws"

	// 1. Unauthenticated WebSocket connection is rejected.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, resp, err := websocket.Dial(ctx, wsURL, nil); err == nil {
		t.Fatal("expected unauthenticated WS dial to fail")
	} else if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated WS, got %d", resp.StatusCode)
	}

	// 2. Register a device via REST API.
	createBody, _ := json.Marshal(map[string]any{
		"name":     "relay-box",
		"fleet":    "factory",
		"platform": "rpi",
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/devices", bytes.NewReader(createBody))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var created deviceCreateResp
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// 3. Connect an observer client and subscribe to prefix "temp" on fleet "factory".
	obsConn, _, err := websocket.Dial(ctx, wsURL+"?token="+adminToken, nil)
	if err != nil {
		t.Fatalf("observer dial: %v", err)
	}
	defer obsConn.CloseNow()

	readFrameOfType(t, ctx, obsConn, "connected")

	if err := wsjson.Write(ctx, obsConn, map[string]any{
		"type":   "subscribe",
		"prefix": "temp",
		"fleet":  "factory",
	}); err != nil {
		t.Fatal(err)
	}

	// 4. Connect the device using its device-scoped token.
	devConn, _, err := websocket.Dial(ctx, wsURL+"?token="+created.Token, nil)
	if err != nil {
		t.Fatalf("device dial: %v", err)
	}

	connFrame := readFrameOfType(t, ctx, devConn, "connected")
	if int64(connFrame["device_id"].(float64)) != created.Device.ID {
		t.Fatalf("expected connected device_id %d, got %v", created.Device.ID, connFrame["device_id"])
	}

	// Observer receives online presence.
	presOnline := readFrameOfType(t, ctx, obsConn, "presence")
	if presOnline["online"] != true || presOnline["uid"] != created.Device.UID {
		t.Fatalf("unexpected online presence: %+v", presOnline)
	}

	// 5. Device sends device.hello with firmware_version, functions, and variables.
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type":             "device.hello",
		"firmware_version": "2.4.1",
		"functions":        []string{"toggle", "lamp"},
		"variables":        map[string]any{"voltage": 3.3},
		"components": []map[string]any{
			{
				"name": "lamp", "type": "light", "function": "lamp",
				"states": map[string]any{"power": "lamp", "brightness": "lamp.brightness"},
				"max":    100, "unit": "%",
			},
			{"name": "mode", "type": "state", "states": map[string]any{"value": "mode"}, "options": []string{"eco", "boost"}},
			{"name": "", "type": "light"},
			{"name": "nameless-type"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	// The console hears the new functions, components and variables at once.
	update := readFrameOfType(t, ctx, obsConn, "device.update")
	if update["device_id"] != float64(created.Device.ID) || len(update["components"].([]any)) != 2 {
		t.Fatalf("unexpected device.update after hello: %+v", update)
	}
	if update["variables"].(map[string]any)["voltage"] != 3.3 {
		t.Fatalf("hello variables missing from device.update: %+v", update)
	}
	// Wait for presence frame emitted by device.hello so DB update is committed.
	readFrameOfType(t, ctx, obsConn, "presence")

	// Device sends variable.set and ping.
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type":  "variable.set",
		"key":   "state",
		"value": "open",
	}); err != nil {
		t.Fatal(err)
	}
	if err := wsjson.Write(ctx, devConn, map[string]any{"type": "ping"}); err != nil {
		t.Fatal(err)
	}
	readFrameOfType(t, ctx, devConn, "pong")
	if changed := readFrameOfType(t, ctx, obsConn, "device.update"); changed["variables"].(map[string]any)["state"] != "open" {
		t.Fatalf("variable.set did not reach the console: %+v", changed)
	}

	// Verify DB state updated by device.hello and variable.set.
	updatedDev, err := model.Find[models.Device](appCtx, created.Device.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updatedDev.Online || updatedDev.FirmwareVersion != "2.4.1" {
		t.Fatalf("expected online device v2.4.1, got online=%v fw=%q", updatedDev.Online, updatedDev.FirmwareVersion)
	}
	updatedDev.Hydrate(nil)
	if len(updatedDev.Components) != 2 {
		t.Fatalf("expected the two well-formed components, got %+v", updatedDev.Components)
	}
	lamp := updatedDev.Components[0]
	if lamp.Name != "lamp" || lamp.Type != "light" || lamp.Function != "lamp" ||
		lamp.States["brightness"] != "lamp.brightness" || lamp.Attrs["max"] != 100.0 || lamp.Attrs["unit"] != "%" {
		t.Fatalf("lamp component not stored as sent: %+v", lamp)
	}
	if mode := updatedDev.Components[1]; len(mode.Options) != 2 || mode.Options[1] != "boost" {
		t.Fatalf("mode options not stored: %+v", mode)
	}
	vars, err := actions.LoadVariablesMap(appCtx, created.Device.ID)
	if err != nil {
		t.Fatal(err)
	}
	if vars["voltage"] != 3.3 || vars["state"] != "open" {
		t.Fatalf("unexpected variables after hello/set: %+v", vars)
	}

	// 6. Device publishes a non-matching event and a matching event.
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type": "publish",
		"name": "pressure/line1",
		"data": "101.3",
	}); err != nil {
		t.Fatal(err)
	}
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type": "publish",
		"name": "temp/boiler",
		"data": "88.2",
	}); err != nil {
		t.Fatal(err)
	}

	evFrame := readFrameOfType(t, ctx, obsConn, "event")
	evMap := evFrame["event"].(map[string]any)
	if evMap["name"] != "temp/boiler" || evMap["data"] != "88.2" {
		t.Fatalf("unexpected event received by observer: %+v", evMap)
	}

	// 7. Remote function invocation round-trip.
	fnDone := make(chan struct{})
	go func() {
		defer close(fnDone)
		callFrame := readFrameOfType(t, ctx, devConn, "function.call")
		if callFrame["name"] != "toggle" || callFrame["arg"] != "on" {
			t.Errorf("unexpected function.call: %+v", callFrame)
			return
		}
		_ = wsjson.Write(ctx, devConn, map[string]any{
			"type":         "function.result",
			"call_id":      callFrame["call_id"],
			"return_value": 1,
		})
	}()

	fnBody, _ := json.Marshal(map[string]any{"arg": "on", "timeout_ms": 2000})
	fnReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/functions/toggle", srv.URL, created.Device.ID), bytes.NewReader(fnBody))
	fnReq.Header.Set("Authorization", "Bearer "+adminToken)
	fnReq.Header.Set("Content-Type", "application/json")
	fnResp, err := http.DefaultClient.Do(fnReq)
	if err != nil {
		t.Fatal(err)
	}
	if fnResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on function call, got %d", fnResp.StatusCode)
	}
	var fnResult map[string]any
	if err := json.NewDecoder(fnResp.Body).Decode(&fnResult); err != nil {
		t.Fatal(err)
	}
	fnResp.Body.Close()
	<-fnDone

	if fnResult["return_value"].(float64) != 1 || fnResult["name"] != "toggle" {
		t.Fatalf("unexpected function result: %+v", fnResult)
	}

	// 8. Remote function timeout -> 504.
	toBody, _ := json.Marshal(map[string]any{"arg": "slow", "timeout_ms": 100})
	toReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/functions/toggle", srv.URL, created.Device.ID), bytes.NewReader(toBody))
	toReq.Header.Set("Authorization", "Bearer "+adminToken)
	toReq.Header.Set("Content-Type", "application/json")
	toResp, err := http.DefaultClient.Do(toReq)
	if err != nil {
		t.Fatal(err)
	}
	toResp.Body.Close()
	if toResp.StatusCode != http.StatusGatewayTimeout {
		t.Fatalf("expected 504 on function timeout, got %d", toResp.StatusCode)
	}

	// 9. Disconnect device -> observer receives offline presence, DB marked offline, function call returns 503.
	devConn.Close(websocket.StatusNormalClosure, "bye")
	presOffline := readFrameOfType(t, ctx, obsConn, "presence")
	if presOffline["online"] != false {
		t.Fatalf("expected offline presence, got %+v", presOffline)
	}

	offlineDev, err := model.Find[models.Device](appCtx, created.Device.ID)
	if err != nil {
		t.Fatal(err)
	}
	if offlineDev.Online {
		t.Fatal("expected device to be marked offline in DB")
	}

	offReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/functions/toggle", srv.URL, created.Device.ID), bytes.NewReader(fnBody))
	offReq.Header.Set("Authorization", "Bearer "+adminToken)
	offReq.Header.Set("Content-Type", "application/json")
	offResp, err := http.DefaultClient.Do(offReq)
	if err != nil {
		t.Fatal(err)
	}
	offResp.Body.Close()
	if offResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for offline device function call, got %d", offResp.StatusCode)
	}
}

func TestDeviceInfoMergesHelloAndLatestSysSample(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	team, _ := newTeam(t, appCtx)
	adminToken := newToken(t, appCtx, team, models.TokenScopeAdmin)
	otherTeam, _ := newTeam(t, appCtx)
	otherToken := newToken(t, appCtx, otherTeam, models.TokenScopeAdmin)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws?token="

	body, _ := json.Marshal(map[string]any{"name": "bench-s3", "platform": "esp32"})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/devices", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var created deviceCreateResp
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	dial := func(token string) *websocket.Conn {
		conn, _, err := websocket.Dial(ctx, wsURL+token, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		readFrameOfType(t, ctx, conn, "connected")
		return conn
	}
	obsConn := dial(adminToken)
	otherConn := dial(otherToken)
	devConn := dial(created.Token)

	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type": "device.hello",
		"info": map[string]any{"chip": "ESP32-S3", "ip": "10.0.0.7", "heap_total": 327680},
	}); err != nil {
		t.Fatal(err)
	}
	hello := readFrameOfType(t, ctx, obsConn, "device.info")
	if hello["info"].(map[string]any)["chip"] != "ESP32-S3" {
		t.Fatalf("hello info not broadcast: %+v", hello)
	}

	// The newer sys sample wins, a null field is skipped, and other channels stay out.
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type": "telemetry",
		"now":  30000,
		"records": []map[string]any{
			{"time": 10000, "channel": "sys", "fields": map[string]any{"heap_free": 200000, "rssi": -70}},
			{"time": 20000, "channel": "sys", "fields": map[string]any{"heap_free": 150000, "uptime_s": 20, "rssi": nil}},
			{"time": 25000, "channel": "bme280", "fields": map[string]any{"temp": 21.5}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	frame := readFrameOfType(t, ctx, obsConn, "device.info")
	info := frame["info"].(map[string]any)
	if info["chip"] != "ESP32-S3" || info["heap_free"] != 150000.0 || info["uptime_s"] != 20.0 {
		t.Fatalf("unexpected merged info: %+v", info)
	}
	if _, ok := info["rssi"]; ok {
		t.Fatalf("rssi came from the older sample: %+v", info)
	}
	if _, ok := info["temp"]; ok {
		t.Fatalf("a non-sys channel leaked into info: %+v", info)
	}

	// The other team's console never hears about this device.
	if err := wsjson.Write(ctx, otherConn, map[string]any{"type": "ping"}); err != nil {
		t.Fatal(err)
	}
	readFrameOfType(t, ctx, otherConn, "pong")
	readCtx, readCancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer readCancel()
	for {
		var f wsFrame
		if err := wsjson.Read(readCtx, otherConn, &f); err != nil {
			break
		}
		if f["type"] == "device.info" {
			t.Fatalf("other team received device info: %+v", f)
		}
	}

	// Refresh asks the device, and its answer reaches the console.
	postInfo := func() int {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/info", srv.URL, created.Device.ID), nil)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := postInfo(); code != http.StatusAccepted {
		t.Fatalf("refresh returned %d", code)
	}
	readFrameOfType(t, ctx, devConn, "device.info.request")
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type": "device.info",
		"info": map[string]any{"heap_free": 99000, "ip": "10.0.0.8"},
	}); err != nil {
		t.Fatal(err)
	}
	refreshed := readFrameOfType(t, ctx, obsConn, "device.info")["info"].(map[string]any)
	if refreshed["heap_free"] != 99000.0 || refreshed["ip"] != "10.0.0.8" || refreshed["chip"] != "ESP32-S3" {
		t.Fatalf("unexpected refreshed info: %+v", refreshed)
	}

	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/devices/%d", srv.URL, created.Device.ID), nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var shown struct {
		Device struct {
			Info          map[string]any `json:"info"`
			InfoUpdatedAt *time.Time     `json:"info_updated_at"`
		} `json:"device"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&shown); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if shown.Device.Info["ip"] != "10.0.0.8" || shown.Device.Info["heap_free"] != 99000.0 || shown.Device.InfoUpdatedAt == nil {
		t.Fatalf("device show missing info: %+v", shown.Device)
	}

	devConn.Close(websocket.StatusNormalClosure, "")
	for readFrameOfType(t, ctx, obsConn, "presence")["online"] != false {
	}
	if code := postInfo(); code != http.StatusServiceUnavailable {
		t.Fatalf("refresh of an offline device returned %d", code)
	}
}

func TestWebSocketDropsDeviceThatStopsAnswering(t *testing.T) {
	app, srv := startLiveTestServer(t, "SOCKET_IDLE_TIMEOUT", "150ms")
	appCtx := app.Context(context.Background())
	team, _ := newTeam(t, appCtx)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws"

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connect := func(name string) (models.Device, *websocket.Conn) {
		device := models.Device{
			TeamID: team.ID, UID: "dev_" + name, Name: name, Fleet: "default", Platform: "esp32",
			FirmwareVersion: "1.0.0", FunctionsJSON: "[]", MetadataJSON: "{}",
		}
		if err := model.Create(appCtx, &device); err != nil {
			t.Fatal(err)
		}
		_, token, err := actions.CreateToken(appCtx, team.ID, name, models.TokenScopeDevice, &device.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		conn, _, err := websocket.Dial(ctx, wsURL+"?token="+token, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		readFrameOfType(t, ctx, conn, "connected")

		return device, conn
	}
	online := func(id int64) bool {
		d, err := model.Find[models.Device](appCtx, id)
		if err != nil {
			t.Fatal(err)
		}
		return d.Online
	}

	// Unplugged: the TCP connection stays open, but nothing reads it or answers pings.
	unplugged, _ := connect("unplugged")
	// Quiet: sends nothing, but its socket still answers pings.
	quiet, quietConn := connect("quiet")
	go func() {
		for {
			if _, _, err := quietConn.Read(context.Background()); err != nil {
				return
			}
		}
	}()

	start := time.Now()
	for online(unplugged.ID) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("unplugged device still online after 5s")
		}
		time.Sleep(25 * time.Millisecond)
	}

	time.Sleep(time.Second - time.Since(start))
	if !online(quiet.ID) {
		t.Fatal("quiet device that answers pings was marked offline")
	}
}
