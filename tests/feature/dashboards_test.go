package feature_test

import (
	"fmt"
	"math"
	"net/http"
	"testing"

	"app/actions"
	"app/models"
	"app/tests"
)

type dashboardResp struct {
	Dashboard models.Dashboard `json:"dashboard"`
}

type dashboardListResp struct {
	Dashboards []models.Dashboard `json:"dashboards"`
}

func TestDashboardsOnlyShowTheTeamsOwnDevices(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	other, _ := newTeam(t, ctx)
	authed := client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin))
	otherAuthed := client.WithToken(newToken(t, ctx, other, models.TokenScopeAdmin))

	lamp := authed.PostJSON("/api/v1/devices", map[string]any{"name": "lamp"}).AssertCreated().JSON[deviceResp]().Device
	theirs := otherAuthed.PostJSON("/api/v1/devices", map[string]any{"name": "theirs"}).AssertCreated().JSON[deviceResp]().Device

	widgets := []map[string]any{
		{"id": "w1", "kind": "control", "device_id": lamp.ID, "component": "light"},
		{"id": "w2", "kind": "chart", "device_id": lamp.ID, "component": "light", "role": "power", "hours": 24},
	}
	created := authed.PostJSON("/api/v1/dashboards", map[string]any{"name": "Living room", "widgets": widgets}).
		AssertCreated().JSON[dashboardResp]().Dashboard
	if created.Name != "Living room" || len(created.Widgets.V) != 2 || created.Widgets.V[1].Hours != 24 {
		t.Fatalf("unexpected dashboard: %+v", created)
	}

	invalid := [][]map[string]any{
		{{"id": "w1", "kind": "control", "device_id": theirs.ID, "component": "light"}},
		{{"id": "w1", "kind": "gauge", "device_id": lamp.ID, "component": "light"}},
		{{"id": "w1", "kind": "chart", "device_id": lamp.ID, "component": "light", "hours": 0}},
		{widgets[0], widgets[0]},
	}
	for _, w := range invalid {
		authed.PostJSON("/api/v1/dashboards", map[string]any{"name": "Bad", "widgets": w}).AssertStatus(http.StatusUnprocessableEntity)
	}

	path := fmt.Sprintf("/api/v1/dashboards/%d", created.ID)
	renamed := authed.PatchJSON(path, map[string]any{"name": "Den"}).AssertOK().JSON[dashboardResp]().Dashboard
	if renamed.Name != "Den" || len(renamed.Widgets.V) != 2 {
		t.Fatalf("renaming changed the widgets: %+v", renamed)
	}
	authed.PatchJSON(path, map[string]any{"widgets": invalid[0]}).AssertStatus(http.StatusUnprocessableEntity)

	otherAuthed.GetJSON(path).AssertNotFound()
	otherAuthed.PatchJSON(path, map[string]any{"name": "Mine"}).AssertNotFound()
	otherAuthed.DeleteJSON(path).AssertNotFound()
	if n := len(otherAuthed.GetJSON("/api/v1/dashboards").AssertOK().JSON[dashboardListResp]().Dashboards); n != 0 {
		t.Fatalf("other team sees %d dashboards", n)
	}

	authed.DeleteJSON(path).AssertNoContent()
	authed.GetJSON(path).AssertNotFound()
}

func TestVariableHistoryChartsNumbersAndSwitches(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	other, _ := newTeam(t, ctx)
	authed := client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin))
	otherAuthed := client.WithToken(newToken(t, ctx, other, models.TokenScopeAdmin))

	device := authed.PostJSON("/api/v1/devices", map[string]any{"name": "porch"}).AssertCreated().JSON[deviceResp]().Device
	put := func(key string, value any) {
		t.Helper()
		authed.PutJSON(fmt.Sprintf("/api/v1/devices/%d/variables/%s", device.ID, key), map[string]any{"value": value}).AssertOK()
	}
	history := func(key string) actions.VariableHistory {
		t.Helper()
		return authed.GetJSON(fmt.Sprintf("/api/v1/devices/%d/variables/%s/history?hours=6", device.ID, key)).AssertOK().JSON[actions.VariableHistory]()
	}

	// Every switch change counts, and repeating a value is not a change.
	for _, on := range []bool{true, false, false, true} {
		put("history_power", on)
	}
	put("history_temp", 21.5)
	put("history_temp", 40)
	put("history_mode", "eco")

	power := history("history_power")
	if power.Step != (6*60*60*1000)/60 || len(power.Points) != 1 || math.Abs(power.Points[0].V-2.0/3) > 1e-9 {
		t.Fatalf("unexpected power history: %+v", power)
	}
	// A sensor's samples are throttled, so the immediate second reading is dropped.
	if temp := history("history_temp"); len(temp.Points) != 1 || temp.Points[0].V != 21.5 {
		t.Fatalf("unexpected temperature history: %+v", temp)
	}
	if mode := history("history_mode"); len(mode.Points) != 0 {
		t.Fatalf("text variables have no history: %+v", mode)
	}

	otherAuthed.GetJSON(fmt.Sprintf("/api/v1/devices/%d/variables/history_power/history", device.ID)).AssertNotFound()
	if h := authed.GetJSON(fmt.Sprintf("/api/v1/devices/%d/variables/history_power/history?hours=500", device.ID)).AssertOK().JSON[actions.VariableHistory](); h.Step != (24*60*60*1000)/60 {
		t.Fatalf("an out-of-range window should fall back to a day: %+v", h)
	}
}
