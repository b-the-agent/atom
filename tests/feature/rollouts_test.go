package feature_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
	"app/tests"
)

type rolloutResp struct {
	Rollout models.Rollout `json:"rollout"`
}

func newRelease(t *testing.T, ctx context.Context, team models.Team, version, fleet string) models.FirmwareRelease {
	t.Helper()
	rel := models.FirmwareRelease{
		TeamID: team.ID, UID: "rel_" + strings.ReplaceAll(version, ".", "") + fleet,
		Version: version, Platform: "esp32", Fleet: fleet,
		Filename: "fw.bin", StoragePath: "firmware/x.bin", SHA256: "abc", SizeBytes: 3,
	}
	if err := model.Create(ctx, &rel); err != nil {
		t.Fatal(err)
	}
	return rel
}

// installed reports a device's update as finished the way a device does: it
// reconnects on the new version.
func installed(t *testing.T, ctx context.Context, team models.Team, deviceID int64, version string) {
	t.Helper()
	device, err := model.Find[models.Device](ctx, deviceID)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &device, db.Values{"firmware_version": version, "online": true}); err != nil {
		t.Fatal(err)
	}
	dep, err := model.Query[models.OTADeployment]().WhereEq("device_id", deviceID).OrderByDesc("id").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := actions.UpdateOTADeploymentStatus(ctx, team.ID, dep.ID, &device, models.OTAStatusRebooting, 100, ""); err != nil {
		t.Fatal(err)
	}
	actions.HandleDeviceHelloOTA(ctx, &device, version)
}

func deploymentsOf(t *testing.T, ctx context.Context, deviceID int64) []models.OTADeployment {
	t.Helper()
	deps, err := model.Query[models.OTADeployment]().WhereEq("device_id", deviceID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return deps
}

func TestRolloutWaitsForManualContinueAndHaltsOnACrash(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	otherTeam, _ := newTeam(t, ctx)
	asA := client.WithToken(newToken(t, ctx, team, models.TokenScopeFleet))
	asB := client.WithToken(newToken(t, ctx, otherTeam, models.TokenScopeAdmin))

	rel := newRelease(t, ctx, team, "2.0.0", "home")
	device := func(name string, tags ...string) models.Device {
		return asA.PostJSON("/api/v1/devices", map[string]any{
			"name": name, "fleet": "home", "platform": "esp32", "firmware_version": "1.0.0", "tags": tags,
		}).AssertCreated().JSON[deviceCreateResp]().Device
	}
	bench := device("bench")
	desk1 := device("desk-1", "desk")
	desk2 := device("desk-2", "desk", "desk")
	other := device("kitchen")
	if got := desk2.Tags; len(got) != 1 || got[0] != "desk" {
		t.Fatalf("tags were not normalized: %v", got)
	}

	created := asA.PostJSON("/api/v1/rollouts", map[string]any{
		"release_id": rel.ID,
		"waves": []map[string]any{
			{"devices": []string{"bench"}, "checks": []string{"came_back", "manual"}},
			{"tag": "desk", "soak": "30m", "checks": []string{"came_back", "no_crash_reboots", "manual"}},
			{"rest": true},
		},
	}).AssertCreated().JSON[rolloutResp]().Rollout
	if created.Fleet != "home" || created.Status != models.RolloutStatusRunning || len(created.Waves) != 3 {
		t.Fatalf("unexpected rollout: %+v", created)
	}
	if w := created.Waves[0]; w.Status != models.WaveStatusInstalling || len(w.Members) != 1 || w.Members[0].DeviceID != bench.ID {
		t.Fatalf("wave 1 should offer only the bench device: %+v", w)
	}
	for _, d := range []models.Device{desk1, desk2, other} {
		if deps := deploymentsOf(t, ctx, d.ID); len(deps) != 0 {
			t.Fatalf("%s was offered the release before wave 1 passed", d.Name)
		}
	}
	rolloutURL := fmt.Sprintf("/api/v1/rollouts/%d", created.ID)

	asA.PostJSON(rolloutURL+"/continue", map[string]any{}).AssertStatus(http.StatusConflict)

	installed(t, ctx, team, bench.ID, "2.0.0")
	if err := actions.EvaluateRollout(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	waiting := asA.GetJSON(rolloutURL).AssertOK().JSON[rolloutResp]().Rollout
	if waiting.Status != models.RolloutStatusWaiting || waiting.Waves[0].Status != models.WaveStatusWaiting {
		t.Fatalf("expected the rollout to wait on wave 1's manual check: %+v", waiting)
	}
	if n, _ := model.Query[models.DeviceEvent]().WhereEq("team_id", team.ID).WhereEq("name", "rollout/waiting").Count(ctx); n != 1 {
		t.Fatalf("expected one rollout/waiting event, got %d", n)
	}

	asB.GetJSON(rolloutURL).AssertNotFound()
	asB.PostJSON(rolloutURL+"/continue", map[string]any{}).AssertNotFound()

	continued := asA.PostJSON(rolloutURL+"/continue", map[string]any{"note": "bench looks good"}).AssertOK().JSON[rolloutResp]().Rollout
	if w := continued.Waves[0]; w.Status != models.WaveStatusPassed || w.Note != "bench looks good" || w.ContinuedBy != "fleet-token" {
		t.Fatalf("wave 1 should record who continued it: %+v", w)
	}
	if w := continued.Waves[1]; w.Status != models.WaveStatusInstalling || len(w.Members) != 2 {
		t.Fatalf("wave 2 should offer both desk devices: %+v", w)
	}
	if deps := deploymentsOf(t, ctx, other.ID); len(deps) != 0 {
		t.Fatal("the rest of the fleet was offered the release before wave 2 passed")
	}

	installed(t, ctx, team, desk1.ID, "2.0.0")
	if err := actions.EvaluateRollout(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if r := asA.GetJSON(rolloutURL).JSON[rolloutResp]().Rollout; r.Waves[1].Status != models.WaveStatusSoaking {
		t.Fatalf("wave 2 should soak once one desk device installed: %+v", r.Waves[1])
	}

	crashed, _ := model.Find[models.Device](ctx, desk1.ID)
	later := date.Now(ctx).Add(time.Minute)
	if err := model.Update(ctx, &crashed, db.Values{"info_json": `{"reset_reason":"panic","uptime_s":20}`, "info_updated_at": &later}); err != nil {
		t.Fatal(err)
	}
	if err := actions.EvaluateRollout(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	halted := asA.GetJSON(rolloutURL).JSON[rolloutResp]().Rollout
	if halted.Status != models.RolloutStatusHalted || !strings.Contains(halted.HaltedReason, "no_crash_reboots failed on desk-1") {
		t.Fatalf("expected a halt naming the crashed device: %+v", halted)
	}
	if halted.Waves[1].Status != models.WaveStatusFailed || halted.Waves[2].Status != models.WaveStatusPending {
		t.Fatalf("unexpected wave states after the halt: %+v", halted.Waves)
	}

	aborted := asA.PostJSON(rolloutURL+"/abort", map[string]any{"note": "panic on boot"}).AssertOK().JSON[rolloutResp]().Rollout
	if aborted.Status != models.RolloutStatusAborted {
		t.Fatalf("expected aborted, got %s", aborted.Status)
	}
	deps := deploymentsOf(t, ctx, desk2.ID)
	if len(deps) != 1 || deps[0].Status != models.OTAStatusFailed || deps[0].ErrorMessage != "rollout aborted" {
		t.Fatalf("the offline desk device should lose its pending offer: %+v", deps)
	}
	if deps := deploymentsOf(t, ctx, other.ID); len(deps) != 0 {
		t.Fatal("an aborted rollout reached the rest of the fleet")
	}
	asA.PostJSON(rolloutURL+"/continue", map[string]any{}).AssertStatus(http.StatusConflict)
}

func TestRolloutJudgesErrorLogsAfterTheSoak(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	asA := client.WithToken(newToken(t, ctx, team, models.TokenScopeFleet))

	rel := newRelease(t, ctx, team, "3.0.0", "lab")
	desk := asA.PostJSON("/api/v1/devices", map[string]any{
		"name": "desk", "fleet": "lab", "firmware_version": "1.0.0", "tags": []string{"desk"},
	}).AssertCreated().JSON[deviceCreateResp]().Device
	rest := asA.PostJSON("/api/v1/devices", map[string]any{
		"name": "shelf", "fleet": "lab", "firmware_version": "1.0.0",
	}).AssertCreated().JSON[deviceCreateResp]().Device

	created := asA.PostJSON("/api/v1/rollouts", map[string]any{
		"release_id": rel.ID,
		"waves": []map[string]any{
			{"tag": "desk", "soak": "1h", "checks": []string{"came_back", "error_logs <= baseline"}},
			{"rest": true},
		},
	}).AssertCreated().JSON[rolloutResp]().Rollout

	client.FreezeSecond()
	installed(t, ctx, team, desk.ID, "3.0.0")
	logs := []models.DeviceLog{}
	for i := range 3 {
		logs = append(logs, models.DeviceLog{DeviceID: desk.ID, LoggedAt: date.Now(ctx).Add(time.Duration(i+1) * time.Minute), Level: "error", Body: "sensor read failed"})
	}
	if err := model.CreateMany(ctx, logs); err != nil {
		t.Fatal(err)
	}

	if err := actions.EvaluateRollout(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	soaking, _ := actions.LoadRollout(ctx, created.ID)
	if soaking.Status != models.RolloutStatusRunning || soaking.Waves[0].Status != models.WaveStatusSoaking {
		t.Fatalf("errors must not halt the wave before its soak ends: %+v", soaking.Waves[0])
	}

	client.Travel(61 * time.Minute)
	if err := actions.EvaluateRollout(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	halted, _ := actions.LoadRollout(ctx, created.ID)
	if halted.Status != models.RolloutStatusHalted || !strings.Contains(halted.HaltedReason, "error_logs <= baseline failed on desk") {
		t.Fatalf("expected the error rate to halt the rollout: %+v", halted)
	}
	if deps := deploymentsOf(t, ctx, rest.ID); len(deps) != 0 {
		t.Fatal("a halted rollout reached the rest of the fleet")
	}

	// Overriding the failure moves on; the rest wave has no checks, so the
	// rollout completes once it is offered.
	done := asA.PostJSON(fmt.Sprintf("/api/v1/rollouts/%d/continue", created.ID), map[string]any{"note": "known flaky sensor"}).
		AssertOK().JSON[rolloutResp]().Rollout
	if done.Status != models.RolloutStatusCompleted {
		t.Fatalf("expected completed, got %s (%s)", done.Status, done.HaltedReason)
	}
	if deps := deploymentsOf(t, ctx, rest.ID); len(deps) != 1 || deps[0].RolloutWaveID == nil {
		t.Fatalf("the rest wave should offer the release to the remaining device: %+v", deps)
	}
}

func TestRolloutRejectsInvalidWaves(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	asA := client.WithToken(newToken(t, ctx, team, models.TokenScopeFleet))
	rel := newRelease(t, ctx, team, "1.1.0", "home")

	for _, waves := range [][]map[string]any{
		{{"rest": true}, {"tag": "desk"}},
		{{"tag": "desk", "devices": []string{"a"}}},
		{{"tag": "desk", "checks": []string{"heap_free > 1"}}},
		{{"tag": "desk", "checks": []string{"reading:sys.heap_free <= baseline"}}},
		{{"tag": "desk", "soak": "soon"}},
	} {
		asA.PostJSON("/api/v1/rollouts", map[string]any{"release_id": rel.ID, "waves": waves}).
			AssertStatus(http.StatusUnprocessableEntity)
	}
	if n, _ := model.Query[models.Rollout]().Count(ctx); n != 0 {
		t.Fatalf("invalid rollouts were stored: %d", n)
	}
}

func TestRolloutHaltsOnAnEmptyWaveAndToleratesAllowedFailures(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	asA := client.WithToken(newToken(t, ctx, team, models.TokenScopeFleet))
	rel := newRelease(t, ctx, team, "7.0.0", "lab")

	ids := []int64{}
	for _, name := range []string{"a", "b", "shelf"} {
		tags := []string{"t"}
		if name == "shelf" {
			tags = nil
		}
		d := asA.PostJSON("/api/v1/devices", map[string]any{"name": name, "fleet": "lab", "firmware_version": "1.0.0", "tags": tags}).
			AssertCreated().JSON[deviceCreateResp]().Device
		online, _ := model.Find[models.Device](ctx, d.ID)
		if err := model.Update(ctx, &online, db.Values{"online": true}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}

	// A misspelled canary must not wave the release through to everyone.
	typo := asA.PostJSON("/api/v1/rollouts", map[string]any{
		"release_id": rel.ID,
		"waves":      []map[string]any{{"devices": []string{"bnech"}, "checks": []string{"manual"}}, {"rest": true}},
	}).AssertCreated().JSON[rolloutResp]().Rollout
	if typo.Status != models.RolloutStatusHalted || !strings.Contains(typo.HaltedReason, "matched this wave") {
		t.Fatalf("an empty wave should halt the rollout: %s (%s)", typo.Status, typo.HaltedReason)
	}
	for _, id := range ids {
		if deps := deploymentsOf(t, ctx, id); len(deps) != 0 {
			t.Fatal("a device was offered the release past an empty canary wave")
		}
	}

	// One open rollout per fleet.
	asA.PostJSON("/api/v1/rollouts", map[string]any{"release_id": rel.ID, "waves": []map[string]any{{"rest": true}}}).
		AssertStatus(http.StatusConflict)
	asA.PostJSON(fmt.Sprintf("/api/v1/rollouts/%d/abort", typo.ID), map[string]any{}).AssertOK()

	created := asA.PostJSON("/api/v1/rollouts", map[string]any{
		"release_id": rel.ID,
		"waves":      []map[string]any{{"tag": "t", "max_failures": 1, "checks": []string{"came_back"}}, {"rest": true}},
	}).AssertCreated().JSON[rolloutResp]().Rollout
	installed(t, ctx, team, ids[0], "7.0.0")
	dep := deploymentsOf(t, ctx, ids[1])[0]
	if _, err := actions.UpdateOTADeploymentStatus(ctx, team.ID, dep.ID, nil, models.OTAStatusFailed, 0, "flash failed"); err != nil {
		t.Fatal(err)
	}
	if err := actions.EvaluateRollout(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	done, _ := actions.LoadRollout(ctx, created.ID)
	if done.Status != models.RolloutStatusCompleted {
		t.Fatalf("one allowed failure should not hold the wave: %s %+v", done.Status, done.Waves[0].Results.V)
	}
	if deps := deploymentsOf(t, ctx, ids[2]); len(deps) != 1 {
		t.Fatalf("the rest wave should reach the untagged device: %+v", deps)
	}
}

func TestRolloutIgnoresCrashesFromBeforeTheWave(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	asA := client.WithToken(newToken(t, ctx, team, models.TokenScopeFleet))
	rel := newRelease(t, ctx, team, "5.0.0", "lab")
	dev := asA.PostJSON("/api/v1/devices", map[string]any{
		"name": "desk", "fleet": "lab", "firmware_version": "5.0.0", "tags": []string{"desk"},
	}).AssertCreated().JSON[deviceCreateResp]().Device

	// It booted from a brownout three days ago and keeps reporting that reason.
	client.FreezeSecond()
	client.Travel(3 * 24 * time.Hour)
	now := date.Now(ctx)
	d, _ := model.Find[models.Device](ctx, dev.ID)
	if err := model.Update(ctx, &d, db.Values{
		"info_json": fmt.Sprintf(`{"reset_reason":"brownout","uptime_s":%d}`, 3*24*3600), "info_updated_at": &now, "online": true,
	}); err != nil {
		t.Fatal(err)
	}

	created := asA.PostJSON("/api/v1/rollouts", map[string]any{
		"release_id": rel.ID,
		"waves":      []map[string]any{{"tag": "desk", "checks": []string{"no_crash_reboots", "manual"}}},
	}).AssertCreated().JSON[rolloutResp]().Rollout
	if created.Status != models.RolloutStatusWaiting {
		t.Fatalf("an old brownout should not halt the rollout: %s (%s)", created.Status, created.HaltedReason)
	}
}
