package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/model"

	"app/actions"
	"app/models"
	"app/tests"
)

type inertiaPage struct {
	Component string         `json:"component"`
	Props     map[string]any `json:"props"`
}

func TestTheDashboardPageRenders(t *testing.T) {
	client := tests.New(t)

	page := client.WithHeader("X-Inertia", "true").
		Get("/").
		AssertOK().
		JSON[inertiaPage]()

	if page.Component != "Dashboard" {
		t.Fatalf("expected Inertia component Dashboard, got %q", page.Component)
	}
	apiToken, _ := page.Props["apiToken"].(string)
	if !strings.HasPrefix(apiToken, "dos_") {
		t.Fatalf("expected usable apiToken prop, got %q", apiToken)
	}
	for _, key := range []string{"devices", "recentEvents", "stats", "fleets"} {
		if _, ok := page.Props[key]; !ok {
			t.Errorf("expected Dashboard prop %q to be present", key)
		}
	}
}

func TestTheDeviceShowPageRenders(t *testing.T) {
	client := tests.New(t)

	device := models.Device{
		UID:             "dev_0011223344556677",
		Name:            "greenhouse-node",
		Fleet:           "farm",
		Platform:        "esp32",
		FirmwareVersion: "1.2.0",
		FunctionsJSON:   `["irrigate"]`,
		MetadataJSON:    `{"zone":"north"}`,
	}
	if err := model.Create(client.Context(), &device); err != nil {
		t.Fatal(err)
	}
	if _, err := actions.UpsertVariable(client.Context(), device.ID, "moisture", 42.5); err != nil {
		t.Fatal(err)
	}

	page := client.WithHeader("X-Inertia", "true").
		Get(fmt.Sprintf("/devices/%d", device.ID)).
		AssertOK().
		JSON[inertiaPage]()

	if page.Component != "DeviceShow" {
		t.Fatalf("expected Inertia component DeviceShow, got %q", page.Component)
	}
	for _, key := range []string{"device", "variables", "recentEvents", "apiToken"} {
		if _, ok := page.Props[key]; !ok {
			t.Errorf("expected DeviceShow prop %q to be present", key)
		}
	}
}
