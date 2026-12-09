package feature_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
)

type releaseResp struct {
	Release models.FirmwareRelease `json:"release"`
}

type releaseListResp struct {
	Releases []models.FirmwareRelease `json:"releases"`
}

type otaDeployResp struct {
	Deployment models.OTADeployment `json:"deployment"`
	Dispatched bool                 `json:"dispatched"`
}

type otaListResp struct {
	Deployments []models.OTADeployment `json:"deployments"`
}

type fleetOTAResp struct {
	Deployments     []models.OTADeployment `json:"deployments"`
	DispatchedCount int                    `json:"dispatched_count"`
}

func uploadRelease(
	t *testing.T,
	ctx context.Context,
	baseURL, token, fieldName, filename string,
	payload []byte,
	fields map[string]string,
) (*http.Response, releaseResp) {
	t.Helper()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if fieldName != "" {
		part, err := mw.CreateFormFile(fieldName, filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/releases", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	var parsed releaseResp
	if resp.StatusCode == http.StatusCreated {
		if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
			resp.Body.Close()
			t.Fatal(err)
		}
		resp.Body.Close()
		t.Cleanup(func() {
			_ = os.Remove(filepath.Join("..", "..", "storage", "app", "private", "firmware", parsed.Release.UID+".bin"))
		})
	}

	return resp, parsed
}

func TestFirmwareReleasesUploadListDownloadDelete(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())

	team, _ := newTeam(t, appCtx)
	adminToken := newToken(t, appCtx, team, models.TokenScopeAdmin)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Missing binary returns 422.
	missingResp, _ := uploadRelease(t, ctx, srv.URL, adminToken, "", "", nil, map[string]string{
		"version": "0.1.0",
	})
	missingResp.Body.Close()
	if missingResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when file is missing, got %d", missingResp.StatusCode)
	}

	// 2. Upload release using "file" field.
	bin1 := []byte("ELF-ESP32-FIRMWARE-IMAGE-V0.2.0-PAYLOAD")
	sum1 := sha256.Sum256(bin1)
	wantSHA1 := hex.EncodeToString(sum1[:])

	resp1, created1 := uploadRelease(t, ctx, srv.URL, adminToken, "file", "app-v0.2.0.bin", bin1, map[string]string{
		"version":  "0.2.0",
		"platform": "esp32",
		"fleet":    "lab",
		"notes":    "Initial OTA build",
	})
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on release upload, got %d", resp1.StatusCode)
	}
	rel1 := created1.Release
	if !strings.HasPrefix(rel1.UID, "rel_") || len(rel1.UID) != 20 {
		t.Fatalf("unexpected release uid: %q", rel1.UID)
	}
	if rel1.Version != "0.2.0" || rel1.Platform != "esp32" || rel1.Fleet != "lab" || rel1.Filename != "app-v0.2.0.bin" {
		t.Fatalf("unexpected release metadata: %+v", rel1)
	}
	if rel1.SHA256 != wantSHA1 || rel1.SizeBytes != int64(len(bin1)) || rel1.Notes != "Initial OTA build" {
		t.Fatalf("unexpected sha/size/notes: %+v", rel1)
	}

	// 3. Upload second release using "binary" field with default fleet/platform.
	bin2 := []byte("RPI-FIRMWARE-V0.3.0")
	resp2, created2 := uploadRelease(t, ctx, srv.URL, adminToken, "binary", "rpi-v0.3.0.bin", bin2, map[string]string{
		"version": "0.3.0",
	})
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on binary field upload, got %d", resp2.StatusCode)
	}
	if created2.Release.Platform != "esp32" || created2.Release.Fleet != "default" {
		t.Fatalf("expected default platform/fleet, got %+v", created2.Release)
	}

	// 4. List with fleet & platform filters.
	listReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/releases?fleet=lab&platform=esp32", nil)
	listReq.Header.Set("Authorization", "Bearer "+adminToken)
	listResp, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatal(err)
	}
	var listed releaseListResp
	if err := json.NewDecoder(listResp.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	listResp.Body.Close()
	if len(listed.Releases) != 1 || listed.Releases[0].ID != rel1.ID {
		t.Fatalf("expected 1 filtered release, got %+v", listed.Releases)
	}

	// 5. Show single release and verify storage_path is omitted.
	showReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/releases/%d", srv.URL, rel1.ID), nil)
	showReq.Header.Set("Authorization", "Bearer "+adminToken)
	showResp, err := http.DefaultClient.Do(showReq)
	if err != nil {
		t.Fatal(err)
	}
	showBytes, _ := io.ReadAll(showResp.Body)
	showResp.Body.Close()
	if showResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on release show, got %d", showResp.StatusCode)
	}
	if strings.Contains(string(showBytes), "storage_path") {
		t.Fatalf("storage_path must not be exposed in JSON: %s", string(showBytes))
	}

	// 6. Download binary and verify headers + SHA-256.
	dlReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/releases/%d/binary", srv.URL, rel1.ID), nil)
	dlReq.Header.Set("Authorization", "Bearer "+adminToken)
	dlResp, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		t.Fatal(err)
	}
	dlBytes, err := io.ReadAll(dlResp.Body)
	dlResp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on binary download, got %d", dlResp.StatusCode)
	}
	if got := dlResp.Header.Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("expected application/octet-stream, got %q", got)
	}
	if got := dlResp.Header.Get("Content-Length"); got != strconv.Itoa(len(bin1)) {
		t.Fatalf("expected Content-Length %d, got %q", len(bin1), got)
	}
	if got := dlResp.Header.Get("X-Firmware-SHA256"); got != wantSHA1 {
		t.Fatalf("expected X-Firmware-SHA256 %q, got %q", wantSHA1, got)
	}
	if got := dlResp.Header.Get("X-Firmware-Version"); got != "0.2.0" {
		t.Fatalf("expected X-Firmware-Version 0.2.0, got %q", got)
	}
	dlSum := sha256.Sum256(dlBytes)
	if hex.EncodeToString(dlSum[:]) != wantSHA1 || !bytes.Equal(dlBytes, bin1) {
		t.Fatalf("downloaded binary mismatch")
	}

	// 7. Delete release -> 204, subsequent GET 404, file removed from disk.
	delReq, _ := http.NewRequestWithContext(ctx, http.MethodDelete, fmt.Sprintf("%s/api/v1/releases/%d", srv.URL, rel1.ID), nil)
	delReq.Header.Set("Authorization", "Bearer "+adminToken)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on release delete, got %d", delResp.StatusCode)
	}

	afterReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/releases/%d", srv.URL, rel1.ID), nil)
	afterReq.Header.Set("Authorization", "Bearer "+adminToken)
	afterResp, err := http.DefaultClient.Do(afterReq)
	if err != nil {
		t.Fatal(err)
	}
	afterResp.Body.Close()
	if afterResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", afterResp.StatusCode)
	}

	storedFile := filepath.Join("..", "..", "storage", "app", "private", "firmware", rel1.UID+".bin")
	if _, err := os.Stat(storedFile); !os.IsNotExist(err) {
		t.Fatalf("expected firmware file %s to be deleted, stat err=%v", storedFile, err)
	}
}

func TestOTASingleDeviceLiveWebSocketLifecycle(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())

	team, _ := newTeam(t, appCtx)
	adminToken := newToken(t, appCtx, team, models.TokenScopeAdmin)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// 1. Upload firmware release v0.2.0.
	fwBytes := []byte("ESP32-OTA-IMAGE-0.2.0")
	resp, relCreated := uploadRelease(t, ctx, srv.URL, adminToken, "file", "fw-0.2.0.bin", fwBytes, map[string]string{
		"version": "0.2.0",
		"fleet":   "lab",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload failed: %d", resp.StatusCode)
	}
	rel := relCreated.Release

	// 2. Register a device.
	devBody, _ := json.Marshal(map[string]any{
		"name":             "sensor-node-1",
		"fleet":            "lab",
		"platform":         "esp32",
		"firmware_version": "0.1.0",
	})
	devReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/devices", bytes.NewReader(devBody))
	devReq.Header.Set("Authorization", "Bearer "+adminToken)
	devReq.Header.Set("Content-Type", "application/json")
	devResp, err := http.DefaultClient.Do(devReq)
	if err != nil {
		t.Fatal(err)
	}
	var devCreated deviceCreateResp
	if err := json.NewDecoder(devResp.Body).Decode(&devCreated); err != nil {
		t.Fatal(err)
	}
	devResp.Body.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws"

	// 3. Connect observer WS and subscribe to "device/" events.
	obsConn, _, err := websocket.Dial(ctx, wsURL+"?token="+adminToken, nil)
	if err != nil {
		t.Fatalf("observer dial: %v", err)
	}
	defer obsConn.CloseNow()
	readFrameOfType(t, ctx, obsConn, "connected")
	if err := wsjson.Write(ctx, obsConn, map[string]any{
		"type":   "subscribe",
		"prefix": "device/",
	}); err != nil {
		t.Fatal(err)
	}

	// 4. Connect device WS and send initial device.hello (0.1.0).
	devConn, _, err := websocket.Dial(ctx, wsURL+"?token="+devCreated.Token, nil)
	if err != nil {
		t.Fatalf("device dial: %v", err)
	}
	defer devConn.CloseNow()
	readFrameOfType(t, ctx, devConn, "connected")
	readFrameOfType(t, ctx, obsConn, "presence")

	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type":             "device.hello",
		"firmware_version": "0.1.0",
	}); err != nil {
		t.Fatal(err)
	}
	readFrameOfType(t, ctx, obsConn, "presence")

	// 5. Trigger OTA deployment for the online device.
	otaBody, _ := json.Marshal(map[string]any{"release_id": rel.ID})
	otaReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/ota", srv.URL, devCreated.Device.ID), bytes.NewReader(otaBody))
	otaReq.Header.Set("Authorization", "Bearer "+adminToken)
	otaReq.Header.Set("Content-Type", "application/json")
	otaResp, err := http.DefaultClient.Do(otaReq)
	if err != nil {
		t.Fatal(err)
	}
	if otaResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on device OTA trigger, got %d", otaResp.StatusCode)
	}
	var deployed otaDeployResp
	if err := json.NewDecoder(otaResp.Body).Decode(&deployed); err != nil {
		t.Fatal(err)
	}
	otaResp.Body.Close()

	if !deployed.Dispatched {
		t.Fatal("expected dispatched=true for online device")
	}
	if !strings.HasPrefix(deployed.Deployment.UID, "ota_") || deployed.Deployment.Status != models.OTAStatusPending {
		t.Fatalf("unexpected deployment: %+v", deployed.Deployment)
	}

	// 6. Device receives ota.update frame.
	updFrame := readFrameOfType(t, ctx, devConn, "ota.update")
	if int64(updFrame["deployment_id"].(float64)) != deployed.Deployment.ID {
		t.Fatalf("unexpected deployment_id in ota.update: %+v", updFrame)
	}
	if updFrame["version"] != "0.2.0" || updFrame["sha256"] != rel.SHA256 {
		t.Fatalf("unexpected ota.update metadata: %+v", updFrame)
	}
	wantURL := fmt.Sprintf("/api/v1/releases/%d/binary", rel.ID)
	if updFrame["url"] != wantURL || int64(updFrame["size_bytes"].(float64)) != rel.SizeBytes {
		t.Fatalf("unexpected ota.update url/size: %+v", updFrame)
	}

	// 7. Device sends downloading -> flashing -> rebooting statuses.
	for _, step := range []struct {
		status   string
		progress int
	}{
		{"downloading", 35},
		{"flashing", 80},
		{"rebooting", 100},
	} {
		if err := wsjson.Write(ctx, devConn, map[string]any{
			"type":          "ota.status",
			"deployment_id": deployed.Deployment.ID,
			"status":        step.status,
			"progress":      step.progress,
			"error":         "",
		}); err != nil {
			t.Fatal(err)
		}

		stFrame := readFrameOfType(t, ctx, obsConn, "ota.status")
		if stFrame["status"] != step.status || int(stFrame["progress"].(float64)) != step.progress {
			t.Fatalf("unexpected ota.status broadcast: %+v", stFrame)
		}
		if int64(stFrame["device_id"].(float64)) != devCreated.Device.ID || int64(stFrame["release_id"].(float64)) != rel.ID {
			t.Fatalf("unexpected device_id/release_id in ota.status: %+v", stFrame)
		}
	}

	// Verify DB row is in rebooting state with started_at set and completed_at nil.
	midDep, err := model.Find[models.OTADeployment](appCtx, deployed.Deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if midDep.Status != models.OTAStatusRebooting || midDep.StartedAt == nil || midDep.CompletedAt != nil {
		t.Fatalf("unexpected mid-flight deployment state: %+v", midDep)
	}

	// 8. Device reboots and sends device.hello with firmware_version == "0.2.0".
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type":             "device.hello",
		"firmware_version": "0.2.0",
	}); err != nil {
		t.Fatal(err)
	}

	doneFrame := readFrameOfType(t, ctx, obsConn, "ota.status")
	if doneFrame["status"] != models.OTAStatusSucceeded || int(doneFrame["progress"].(float64)) != 100 {
		t.Fatalf("expected auto-succeeded ota.status on device.hello, got %+v", doneFrame)
	}

	finalDep, err := model.Find[models.OTADeployment](appCtx, deployed.Deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finalDep.Status != models.OTAStatusSucceeded || finalDep.Progress != 100 || finalDep.CompletedAt == nil {
		t.Fatalf("expected succeeded deployment with completed_at, got %+v", finalDep)
	}

	// Verify device/ota events were persisted to the event bus/DB.
	otaEvs, err := model.Query[models.DeviceEvent]().WhereEq("name", "device/ota").Get(appCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(otaEvs) < 4 {
		t.Fatalf("expected at least 4 device/ota events (downloading/flashing/rebooting/succeeded), got %d", len(otaEvs))
	}

	// Verify GET /api/v1/ota and GET /api/v1/devices/{device}/ota return hydrated deployments.
	allReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/ota?device_id=%d&release_id=%d", srv.URL, devCreated.Device.ID, rel.ID), nil)
	allReq.Header.Set("Authorization", "Bearer "+adminToken)
	allResp, err := http.DefaultClient.Do(allReq)
	if err != nil {
		t.Fatal(err)
	}
	var allDeps otaListResp
	if err := json.NewDecoder(allResp.Body).Decode(&allDeps); err != nil {
		t.Fatal(err)
	}
	allResp.Body.Close()
	if len(allDeps.Deployments) != 1 || allDeps.Deployments[0].ReleaseVersion != "0.2.0" || allDeps.Deployments[0].DeviceName != "sensor-node-1" {
		t.Fatalf("unexpected hydrated deployments: %+v", allDeps.Deployments)
	}
}

func TestOTAOfflinePendingPushOnReconnect(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())

	team, _ := newTeam(t, appCtx)
	adminToken := newToken(t, appCtx, team, models.TokenScopeAdmin)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	resp, relCreated := uploadRelease(t, ctx, srv.URL, adminToken, "file", "fw-0.4.0.bin", []byte("OFFLINE-OTA-0.4.0"), map[string]string{
		"version": "0.4.0",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload failed: %d", resp.StatusCode)
	}
	rel := relCreated.Release

	devBody, _ := json.Marshal(map[string]any{
		"name":             "sleepy-sensor",
		"fleet":            "default",
		"platform":         "esp32",
		"firmware_version": "0.1.0",
	})
	devReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/devices", bytes.NewReader(devBody))
	devReq.Header.Set("Authorization", "Bearer "+adminToken)
	devReq.Header.Set("Content-Type", "application/json")
	devResp, err := http.DefaultClient.Do(devReq)
	if err != nil {
		t.Fatal(err)
	}
	var devCreated deviceCreateResp
	if err := json.NewDecoder(devResp.Body).Decode(&devCreated); err != nil {
		t.Fatal(err)
	}
	devResp.Body.Close()

	// Trigger OTA while device is offline.
	otaBody, _ := json.Marshal(map[string]any{"release_id": rel.ID})
	otaReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/ota", srv.URL, devCreated.Device.ID), bytes.NewReader(otaBody))
	otaReq.Header.Set("Authorization", "Bearer "+adminToken)
	otaReq.Header.Set("Content-Type", "application/json")
	otaResp, err := http.DefaultClient.Do(otaReq)
	if err != nil {
		t.Fatal(err)
	}
	var deployed otaDeployResp
	if err := json.NewDecoder(otaResp.Body).Decode(&deployed); err != nil {
		t.Fatal(err)
	}
	otaResp.Body.Close()
	if deployed.Dispatched {
		t.Fatal("expected dispatched=false for offline device")
	}

	// Device later connects and sends device.hello -> automatically receives pending ota.update.
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws"
	devConn, _, err := websocket.Dial(ctx, wsURL+"?token="+devCreated.Token, nil)
	if err != nil {
		t.Fatalf("device dial: %v", err)
	}
	defer devConn.CloseNow()
	readFrameOfType(t, ctx, devConn, "connected")

	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type":             "device.hello",
		"firmware_version": "0.1.0",
	}); err != nil {
		t.Fatal(err)
	}

	updFrame := readFrameOfType(t, ctx, devConn, "ota.update")
	if int64(updFrame["deployment_id"].(float64)) != deployed.Deployment.ID || updFrame["version"] != "0.4.0" {
		t.Fatalf("unexpected pending ota.update on reconnect: %+v", updFrame)
	}

	// Like an ESP8266, the device drops the socket while downloading and next says hello on the
	// new version, never having reported "rebooting".
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type":          "ota.status",
		"deployment_id": deployed.Deployment.ID,
		"status":        "downloading",
		"progress":      0,
	}); err != nil {
		t.Fatal(err)
	}
	waitForDeploymentStatus(t, appCtx, deployed.Deployment.ID, models.OTAStatusDownloading)
	devConn.Close(websocket.StatusNormalClosure, "")

	rebootedConn, _, err := websocket.Dial(ctx, wsURL+"?token="+devCreated.Token, nil)
	if err != nil {
		t.Fatalf("device redial: %v", err)
	}
	defer rebootedConn.CloseNow()
	readFrameOfType(t, ctx, rebootedConn, "connected")
	if err := wsjson.Write(ctx, rebootedConn, map[string]any{
		"type":             "device.hello",
		"firmware_version": "0.4.0",
	}); err != nil {
		t.Fatal(err)
	}
	waitForDeploymentStatus(t, appCtx, deployed.Deployment.ID, models.OTAStatusSucceeded)
}

func waitForDeploymentStatus(t *testing.T, ctx context.Context, id int64, status string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		dep, err := model.Find[models.OTADeployment](ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if dep.Status == status {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("deployment %d stayed %q, want %q", id, dep.Status, status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestOTAFleetRollout(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())

	team, _ := newTeam(t, appCtx)
	adminToken := newToken(t, appCtx, team, models.TokenScopeAdmin)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	resp, relCreated := uploadRelease(t, ctx, srv.URL, adminToken, "file", "fw-0.5.0.bin", []byte("FLEET-OTA-0.5.0"), map[string]string{
		"version": "0.5.0",
		"fleet":   "factory",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload failed: %d", resp.StatusCode)
	}
	rel := relCreated.Release

	createDevice := func(name, fleet string) deviceCreateResp {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"name": name, "fleet": fleet, "platform": "esp32"})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/devices", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.Header.Set("Content-Type", "application/json")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var out deviceCreateResp
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return out
	}

	onlineDev := createDevice("factory-1", "factory")
	_ = createDevice("factory-2", "factory")
	_ = createDevice("other-1", "other")

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws"
	devConn, _, err := websocket.Dial(ctx, wsURL+"?token="+onlineDev.Token, nil)
	if err != nil {
		t.Fatalf("device dial: %v", err)
	}
	defer devConn.CloseNow()
	readFrameOfType(t, ctx, devConn, "connected")

	// 1. Rollout to entire "factory" fleet (online_only: false) -> 2 deployments, 1 dispatched.
	allBody, _ := json.Marshal(map[string]any{"release_id": rel.ID, "online_only": false})
	allReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/fleets/factory/ota", bytes.NewReader(allBody))
	allReq.Header.Set("Authorization", "Bearer "+adminToken)
	allReq.Header.Set("Content-Type", "application/json")
	allResp, err := http.DefaultClient.Do(allReq)
	if err != nil {
		t.Fatal(err)
	}
	if allResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on fleet rollout, got %d", allResp.StatusCode)
	}
	var allOut fleetOTAResp
	if err := json.NewDecoder(allResp.Body).Decode(&allOut); err != nil {
		t.Fatal(err)
	}
	allResp.Body.Close()

	if len(allOut.Deployments) != 2 || allOut.DispatchedCount != 1 {
		t.Fatalf("expected 2 deployments and 1 dispatched, got len=%d dispatched=%d", len(allOut.Deployments), allOut.DispatchedCount)
	}

	updFrame := readFrameOfType(t, ctx, devConn, "ota.update")
	if updFrame["version"] != "0.5.0" {
		t.Fatalf("unexpected fleet ota.update: %+v", updFrame)
	}

	// 2. Rollout with online_only: true -> 1 deployment, 1 dispatched.
	onBody, _ := json.Marshal(map[string]any{"release_id": rel.ID, "online_only": true})
	onReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/fleets/factory/ota", bytes.NewReader(onBody))
	onReq.Header.Set("Authorization", "Bearer "+adminToken)
	onReq.Header.Set("Content-Type", "application/json")
	onResp, err := http.DefaultClient.Do(onReq)
	if err != nil {
		t.Fatal(err)
	}
	var onOut fleetOTAResp
	if err := json.NewDecoder(onResp.Body).Decode(&onOut); err != nil {
		t.Fatal(err)
	}
	onResp.Body.Close()

	if len(onOut.Deployments) != 1 || onOut.DispatchedCount != 1 || onOut.Deployments[0].DeviceID != onlineDev.Device.ID {
		t.Fatalf("unexpected online_only fleet rollout: %+v", onOut)
	}
}

func TestStagedUpdateInstallsWhenAnOperatorAppliesIt(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())
	team, _ := newTeam(t, appCtx)
	adminToken := newToken(t, appCtx, team, models.TokenScopeAdmin)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	device := models.Device{TeamID: team.ID, UID: "dev_staged", Name: "desk", FunctionsJSON: "[]", MetadataJSON: "{}"}
	if err := model.Create(appCtx, &device); err != nil {
		t.Fatal(err)
	}
	_, deviceToken, err := actions.CreateToken(appCtx, team.ID, "desk", models.TokenScopeDevice, &device.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	rel := models.FirmwareRelease{TeamID: team.ID, UID: "rel_staged", Version: "0.5.0", Filename: "fw.bin", StoragePath: "firmware/x.bin", SHA256: "abc", SizeBytes: 3}
	if err := model.Create(appCtx, &rel); err != nil {
		t.Fatal(err)
	}

	devConn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws?token="+deviceToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer devConn.CloseNow()
	readFrameOfType(t, ctx, devConn, "connected")

	dep, _, err := actions.CreateOTADeployment(appCtx, device, rel, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	readFrameOfType(t, ctx, devConn, "ota.update")

	apply := func() *http.Response {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/ota/%d/apply", srv.URL, dep.ID), nil)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if resp := apply(); resp.StatusCode != http.StatusConflict {
		t.Fatalf("applying an update the device has not staged should conflict, got %d", resp.StatusCode)
	}

	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type": "ota.status", "deployment_id": dep.ID, "status": "staged", "progress": 100, "error": "waiting for idle",
	}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, _ := model.Find[models.OTADeployment](appCtx, dep.ID)
		if got.Status == models.OTAStatusStaged && got.ErrorMessage == "waiting for idle" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the staged status was not stored: %+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if resp := apply(); resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 when applying a staged update, got %d", resp.StatusCode)
	}
	frame := readFrameOfType(t, ctx, devConn, "ota.apply")
	if int64(frame["deployment_id"].(float64)) != dep.ID {
		t.Fatalf("unexpected ota.apply frame: %+v", frame)
	}
}

// A device without its own HTTP path, such as a Thread node behind a gateway,
// reads its image over the socket in chunks; only its own deployments.
func TestOTAImageChunksOverTheSocket(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	deploy := func(team models.Team, image []byte) (string, int64) {
		t.Helper()
		admin := newToken(t, appCtx, team, models.TokenScopeAdmin)
		_, rel := uploadRelease(t, ctx, srv.URL, admin, "file", "fw.bin", image, map[string]string{"version": "0.2.0"})
		body, _ := json.Marshal(map[string]any{"name": "node", "firmware_version": "0.1.0"})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/devices", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+admin)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var dev deviceCreateResp
		_ = json.NewDecoder(resp.Body).Decode(&dev)
		resp.Body.Close()

		body, _ = json.Marshal(map[string]any{"release_id": rel.Release.ID})
		req, _ = http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/ota", srv.URL, dev.Device.ID), bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+admin)
		req.Header.Set("Content-Type", "application/json")
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var deployed otaDeployResp
		_ = json.NewDecoder(resp.Body).Decode(&deployed)
		resp.Body.Close()
		if deployed.Deployment.ID == 0 {
			t.Fatalf("deploy failed: %d", resp.StatusCode)
		}
		return dev.Token, deployed.Deployment.ID
	}

	team, _ := newTeam(t, appCtx)
	otherTeam, _ := newTeam(t, appCtx)
	image := bytes.Repeat([]byte("0123456789abcdef"), 400) // 6400 bytes: more than one chunk
	token, depID := deploy(team, image)
	_, sameTeamDep := deploy(team, []byte("another device's image"))
	_, otherTeamDep := deploy(otherTeam, []byte("another team's image"))

	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws?token="+token, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readFrameOfType(t, ctx, conn, "connected")

	chunk := func(dep, offset int64, length int) wsFrame {
		t.Helper()
		if err := wsjson.Write(ctx, conn, map[string]any{"type": "ota.chunk", "deployment_id": dep, "offset": offset, "length": length}); err != nil {
			t.Fatal(err)
		}
		return readFrameOfType(t, ctx, conn, "ota.data")
	}

	var got []byte
	for offset := int64(0); offset < int64(len(image)); {
		reply := chunk(depID, offset, 5000)
		if reply["error"] != nil || int64(reply["size"].(float64)) != int64(len(image)) || int64(reply["offset"].(float64)) != offset {
			t.Fatalf("chunk at %d: %+v", offset, reply)
		}
		data, err := base64.StdEncoding.DecodeString(reply["data"].(string))
		if err != nil || len(data) == 0 || len(data) > actions.MaxOTAChunk {
			t.Fatalf("chunk at %d: %d bytes, %v", offset, len(data), err)
		}
		got = append(got, data...)
		offset += int64(len(data))
	}
	if !bytes.Equal(got, image) {
		t.Fatal("reassembled image differs from the release")
	}

	for name, dep := range map[string]int64{"same team": sameTeamDep, "other team": otherTeamDep} {
		if reply := chunk(dep, 0, 1024); reply["error"] == nil || reply["data"] != nil {
			t.Fatalf("%s deployment: expected an error, got %+v", name, reply)
		}
	}
	if reply := chunk(depID, int64(len(image))+1, 1024); reply["error"] == nil {
		t.Fatalf("offset past the end: expected an error, got %+v", reply)
	}

	// A frame the server cannot read is answered, and the download carries on.
	bad := `{"type":"telemetry","records":[{"time":1,"channel":"sys","fields":{"heap_free":"lots"}}]}`
	if err := conn.Write(ctx, websocket.MessageText, []byte(bad)); err != nil {
		t.Fatal(err)
	}
	readFrameOfType(t, ctx, conn, "error")
	if reply := chunk(depID, 0, 1024); reply["error"] != nil {
		t.Fatalf("after an unreadable frame: %+v", reply)
	}
}
