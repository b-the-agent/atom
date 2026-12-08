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

	_, adminToken, err := actions.CreateToken(appCtx, "ws-admin", models.TokenScopeAdmin, nil)
	if err != nil {
		t.Fatal(err)
	}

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
		"functions":        []string{"toggle"},
		"variables":        map[string]any{"voltage": 3.3},
	}); err != nil {
		t.Fatal(err)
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

	// Verify DB state updated by device.hello and variable.set.
	updatedDev, err := model.Find[models.Device](appCtx, created.Device.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updatedDev.Online || updatedDev.FirmwareVersion != "2.4.1" {
		t.Fatalf("expected online device v2.4.1, got online=%v fw=%q", updatedDev.Online, updatedDev.FirmwareVersion)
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
