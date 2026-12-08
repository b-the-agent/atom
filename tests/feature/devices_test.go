package feature_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/actions"
	"app/models"
	"app/tests"
)

type deviceCreateResp struct {
	Device models.Device `json:"device"`
	Token  string        `json:"token"`
}

type deviceResp struct {
	Device models.Device `json:"device"`
}

type deviceListResp struct {
	Devices []models.Device `json:"devices"`
}

type variablesResp struct {
	Variables map[string]any `json:"variables"`
}

type variablePutResp struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func TestDevicesAndVariablesCRUD(t *testing.T) {
	client := tests.New(t)
	_, adminToken, err := actions.CreateToken(client.Context(), "test-admin", models.TokenScopeAdmin, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Unauthenticated request fails with 401.
	client.GetJSON("/api/v1/devices").AssertStatus(http.StatusUnauthorized)

	// Query param auth also works.
	client.GetJSON("/api/v1/devices?token=" + adminToken).AssertOK()

	authed := client.WithToken(adminToken)

	// Validation failure on missing name.
	authed.PostJSON("/api/v1/devices", map[string]any{}).AssertStatus(http.StatusUnprocessableEntity)

	// Create device -> returns device + device-scoped plaintext token.
	created := authed.PostJSON("/api/v1/devices", map[string]any{
		"name":             "kitchen-sensor",
		"fleet":            "home",
		"platform":         "esp32",
		"firmware_version": "1.0.0",
		"metadata":         map[string]any{"room": "kitchen"},
	}).AssertCreated().JSON[deviceCreateResp]()

	if !strings.HasPrefix(created.Device.UID, "dev_") {
		t.Fatalf("expected dev_ uid prefix, got %q", created.Device.UID)
	}
	if !strings.HasPrefix(created.Token, "dos_") {
		t.Fatalf("expected dos_ device token, got %q", created.Token)
	}

	// Upsert variables (create + update).
	put1 := authed.PutJSON(fmt.Sprintf("/api/v1/devices/%d/variables/temp_c", created.Device.ID), map[string]any{
		"value": 21.5,
	}).AssertOK().JSON[variablePutResp]()
	if put1.Key != "temp_c" || put1.Value != 21.5 {
		t.Fatalf("unexpected variable response: %+v", put1)
	}

	authed.PutJSON(fmt.Sprintf("/api/v1/devices/%d/variables/temp_c", created.Device.ID), map[string]any{
		"value": 22.8,
	}).AssertOK()

	authed.PutJSON(fmt.Sprintf("/api/v1/devices/%d/variables/status", created.Device.ID), map[string]any{
		"value": "nominal",
	}).AssertOK()

	vars := authed.GetJSON(fmt.Sprintf("/api/v1/devices/%d/variables", created.Device.ID)).
		AssertOK().JSON[variablesResp]()
	if vars.Variables["temp_c"] != 22.8 || vars.Variables["status"] != "nominal" {
		t.Fatalf("unexpected variables map: %+v", vars.Variables)
	}

	// Patch device partial fields.
	patched := authed.PatchJSON(fmt.Sprintf("/api/v1/devices/%d", created.Device.ID), map[string]any{
		"firmware_version": "1.1.0",
		"functions":        []string{"reboot", "blink"},
	}).AssertOK().JSON[deviceResp]()
	if patched.Device.Name != "kitchen-sensor" {
		t.Fatalf("expected name unchanged, got %q", patched.Device.Name)
	}
	if patched.Device.FirmwareVersion != "1.1.0" {
		t.Fatalf("expected firmware 1.1.0, got %q", patched.Device.FirmwareVersion)
	}
	if len(patched.Device.Functions) != 2 {
		t.Fatalf("expected 2 functions, got %v", patched.Device.Functions)
	}

	// List devices returns hydrated variables and functions.
	listed := authed.GetJSON("/api/v1/devices?fleet=home").AssertOK().JSON[deviceListResp]()
	if len(listed.Devices) != 1 {
		t.Fatalf("expected 1 device, got %d", len(listed.Devices))
	}
	if listed.Devices[0].Variables["temp_c"] != 22.8 {
		t.Fatalf("expected hydrated temp_c=22.8, got %+v", listed.Devices[0].Variables)
	}

	// Show single device.
	shown := authed.GetJSON(fmt.Sprintf("/api/v1/devices/%d", created.Device.ID)).AssertOK().JSON[deviceResp]()
	if shown.Device.UID != created.Device.UID {
		t.Fatalf("unexpected device uid %q", shown.Device.UID)
	}

	// Delete device -> 204 and cascades.
	authed.DeleteJSON(fmt.Sprintf("/api/v1/devices/%d", created.Device.ID)).AssertStatus(http.StatusNoContent)
	authed.GetJSON(fmt.Sprintf("/api/v1/devices/%d", created.Device.ID)).AssertNotFound()
}
