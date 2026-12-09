package feature_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/actions"
	"app/eventbus"
	"app/models"
	"app/tests"
)

type fleetResp struct {
	Fleet       models.Fleet           `json:"fleet"`
	Deployments []models.OTADeployment `json:"deployments"`
}

type fleetListResp struct {
	Fleets []models.Fleet `json:"fleets"`
}

func TestFleetsAreTeamScopedRecords(t *testing.T) {
	client := tests.New(t)
	team, _ := newTeam(t, client.Context())
	other, _ := newTeam(t, client.Context())
	authed := client.WithToken(newToken(t, client.Context(), team, models.TokenScopeAdmin))
	otherAuthed := client.WithToken(newToken(t, client.Context(), other, models.TokenScopeAdmin))

	created := authed.PostJSON("/api/v1/fleets", map[string]any{
		"name": "greenhouse", "description": "Soil sensors", "platform": "esp32",
	}).AssertCreated().JSON[fleetResp]()
	if created.Fleet.Name != "greenhouse" || created.Fleet.Platform != "esp32" {
		t.Fatalf("unexpected fleet: %+v", created.Fleet)
	}
	authed.PostJSON("/api/v1/fleets", map[string]any{"name": "greenhouse"}).AssertStatus(http.StatusUnprocessableEntity)
	authed.PostJSON("/api/v1/fleets", map[string]any{"name": "a/b"}).AssertStatus(http.StatusUnprocessableEntity)

	// Naming a fleet that doesn't exist yet creates it, as plain labels used to work.
	authed.PostJSON("/api/v1/devices", map[string]any{"name": "probe", "fleet": "lab"}).AssertCreated()

	listed := authed.GetJSON("/api/v1/fleets").AssertOK().JSON[fleetListResp]()
	if len(listed.Fleets) != 2 || listed.Fleets[0].Name != "greenhouse" || listed.Fleets[1].Name != "lab" || listed.Fleets[1].DeviceCount != 1 {
		t.Fatalf("unexpected fleets: %+v", listed.Fleets)
	}

	otherAuthed.GetJSON("/api/v1/fleets/greenhouse").AssertNotFound()
	otherAuthed.PatchJSON("/api/v1/fleets/greenhouse", map[string]any{"description": "mine"}).AssertNotFound()
	if n := len(otherAuthed.GetJSON("/api/v1/fleets").AssertOK().JSON[fleetListResp]().Fleets); n != 0 {
		t.Fatalf("other team sees %d fleets", n)
	}
}

func TestReleasingFleetFirmwareUpdatesEligibleDevices(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	authed := client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin))

	newDevice := func(name, fleet, platform, version string, development bool) models.Device {
		t.Helper()
		if _, err := actions.EnsureFleet(ctx, team.ID, fleet); err != nil {
			t.Fatal(err)
		}
		d := models.Device{
			TeamID: team.ID, UID: "dev_" + name, Name: name, Fleet: fleet,
			Platform: platform, FirmwareVersion: version, Development: development,
		}
		if err := model.Create(ctx, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	newFleetRelease := func(version, fleet, platform string) models.FirmwareRelease {
		t.Helper()
		r := models.FirmwareRelease{
			TeamID: team.ID, UID: "rel_" + fleet + version, Version: version, Platform: platform,
			Fleet: fleet, Filename: "fw.bin", StoragePath: "firmware/x.bin", SHA256: "00",
		}
		if err := model.Create(ctx, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}

	behind := newDevice("behind", "lab", "esp32", "1.0.0", false)
	newDevice("dev-board", "lab", "esp32", "1.0.0", true)
	newDevice("current", "lab", "generic", "2.0.0", false)
	newDevice("wrong-chip", "lab", "argon", "1.0.0", false)
	newcomer := newDevice("newcomer", "attic", "esp32", "0.1.0", false)
	release := newFleetRelease("2.0.0", "lab", "esp32")

	released := authed.PutJSON("/api/v1/fleets/lab/firmware", map[string]any{"release_id": release.ID}).
		AssertOK().JSON[fleetResp]()
	if len(released.Deployments) != 1 || released.Deployments[0].DeviceID != behind.ID {
		t.Fatalf("expected one deployment for %d, got %+v", behind.ID, released.Deployments)
	}
	f := released.Fleet
	if f.FirmwareReleaseID == nil || *f.FirmwareReleaseID != release.ID || f.DeviceCount != 4 || f.UpToDateCount != 1 || f.DevelopmentCount != 1 {
		t.Fatalf("unexpected fleet after release: %+v", f)
	}

	// A device moved into the fleet picks up its release.
	moved := authed.PostJSON("/api/v1/fleets/lab/devices", map[string]any{"device_ids": []int64{newcomer.ID}}).
		AssertOK().JSON[fleetResp]()
	if len(moved.Deployments) != 1 || moved.Deployments[0].DeviceID != newcomer.ID {
		t.Fatalf("expected the moved device to update, got %+v", moved.Deployments)
	}

	// Reconnecting with an update on its way, or after this release already failed, queues nothing more.
	if dep, err := actions.SyncDeviceFirmware(ctx, behind); err != nil || dep != nil {
		t.Fatalf("expected no second deployment while one is pending, got %+v, %v", dep, err)
	}
	started := db.Values{"status": models.OTAStatusFailed, "started_at": time.Now().UTC()}
	if _, err := db.Table("ota_deployments").WhereEq("device_id", behind.ID).Update(ctx, started); err != nil {
		t.Fatal(err)
	}
	if dep, err := actions.SyncDeviceFirmware(ctx, behind); err != nil || dep != nil {
		t.Fatalf("expected a failed release not to be retried, got %+v, %v", dep, err)
	}

	// Becoming a development device withdraws a queued update; leaving development queues it again.
	authed.PatchJSON(fmt.Sprintf("/api/v1/devices/%d", newcomer.ID), map[string]any{"development": true}).AssertOK()
	withdrawn, err := model.Find[models.OTADeployment](ctx, moved.Deployments[0].ID)
	if err != nil || withdrawn.Status != models.OTAStatusFailed {
		t.Fatalf("expected the queued update to be withdrawn, got %q (%v)", withdrawn.Status, err)
	}
	authed.PatchJSON(fmt.Sprintf("/api/v1/devices/%d", newcomer.ID), map[string]any{"development": false}).AssertOK()
	requeued, err := model.Query[models.OTADeployment]().WhereEq("device_id", newcomer.ID).WhereEq("status", models.OTAStatusPending).Count(ctx)
	if err != nil || requeued != 1 {
		t.Fatalf("expected the update to be queued again, got %d (%v)", requeued, err)
	}

	// Firmware for another platform can't be released to a fleet that names its platform.
	authed.PatchJSON("/api/v1/fleets/lab", map[string]any{"platform": "argon"}).AssertOK()
	authed.PutJSON("/api/v1/fleets/lab/firmware", map[string]any{"release_id": release.ID}).
		AssertStatus(http.StatusUnprocessableEntity)

	cleared := authed.PatchJSON("/api/v1/fleets/lab", map[string]any{"platform": "", "description": ""}).AssertOK().JSON[fleetResp]()
	if cleared.Fleet.Platform != "" {
		t.Fatalf("expected the platform to clear, got %q", cleared.Fleet.Platform)
	}

	unreleased := authed.DeleteJSON("/api/v1/fleets/lab/firmware").AssertOK().JSON[fleetResp]()
	if unreleased.Fleet.FirmwareReleaseID != nil {
		t.Fatalf("expected no released firmware, got %v", *unreleased.Fleet.FirmwareReleaseID)
	}
}

func TestRenamingAndDeletingFleets(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	authed := client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin))

	device := authed.PostJSON("/api/v1/devices", map[string]any{"name": "probe", "fleet": "lab"}).
		AssertCreated().JSON[deviceCreateResp]().Device
	release := models.FirmwareRelease{
		TeamID: team.ID, UID: "rel_1", Version: "1.0.0", Fleet: "lab",
		Filename: "fw.bin", StoragePath: "firmware/x.bin", SHA256: "00",
	}
	if err := model.Create(ctx, &release); err != nil {
		t.Fatal(err)
	}

	authed.PatchJSON("/api/v1/fleets/lab", map[string]any{"name": "greenhouse"}).AssertOK()
	moved := authed.GetJSON(fmt.Sprintf("/api/v1/devices/%d", device.ID)).AssertOK().JSON[deviceResp]()
	if moved.Device.Fleet != "greenhouse" {
		t.Fatalf("device stayed in fleet %q", moved.Device.Fleet)
	}
	renamed, err := model.Find[models.FirmwareRelease](ctx, release.ID)
	if err != nil || renamed.Fleet != "greenhouse" {
		t.Fatalf("release stayed in fleet %q (%v)", renamed.Fleet, err)
	}

	authed.DeleteJSON("/api/v1/fleets/greenhouse").AssertStatus(http.StatusConflict)
	authed.DeleteJSON(fmt.Sprintf("/api/v1/devices/%d", device.ID)).AssertNoContent()
	authed.DeleteJSON("/api/v1/fleets/greenhouse").AssertNoContent()
	authed.GetJSON("/api/v1/fleets/greenhouse").AssertNotFound()

	orphan, err := model.Find[models.FirmwareRelease](ctx, release.ID)
	if err != nil || orphan.Fleet != models.DefaultFleet {
		t.Fatalf("release left in fleet %q (%v)", orphan.Fleet, err)
	}
}

func TestDeviceConnectingOnOldFirmwareGetsTheFleetRelease(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())
	team, _ := newTeam(t, appCtx)

	fleet, err := actions.EnsureFleet(appCtx, team.ID, "lab")
	if err != nil {
		t.Fatal(err)
	}
	device := models.Device{TeamID: team.ID, UID: "dev_hello", Name: "probe", Fleet: "lab", Platform: "esp32", FirmwareVersion: "1.0.0"}
	if err := model.Create(appCtx, &device); err != nil {
		t.Fatal(err)
	}
	_, deviceToken, err := actions.CreateToken(appCtx, team.ID, "probe", models.TokenScopeDevice, &device.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	release := models.FirmwareRelease{
		TeamID: team.ID, UID: "rel_hello", Version: "2.0.0", Platform: "esp32", Fleet: "lab",
		Filename: "fw.bin", StoragePath: "firmware/x.bin", SHA256: "00",
	}
	if err := model.Create(appCtx, &release); err != nil {
		t.Fatal(err)
	}
	// Released without queuing anything, so only the hello can start the update...
	if err := model.Update(appCtx, &fleet, db.Values{"firmware_release_id": &release.ID}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws?token="+deviceToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readFrameOfType(t, ctx, conn, "connected")
	if err := wsjson.Write(ctx, conn, map[string]any{"type": "device.hello", "firmware_version": "1.0.0"}); err != nil {
		t.Fatal(err)
	}

	update := readFrameOfType(t, ctx, conn, "ota.update")
	if update["version"] != "2.0.0" {
		t.Fatalf("expected an update to 2.0.0, got %+v", update)
	}

	// The device flashes, then comes back on its old firmware: the update failed, and isn't retried.
	if _, err := db.Table("ota_deployments").WhereEq("device_id", device.ID).
		Update(appCtx, db.Values{"status": models.OTAStatusRebooting, "started_at": time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	conn.CloseNow()
	conn, _, err = websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws?token="+deviceToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readFrameOfType(t, ctx, conn, "connected")
	if err := wsjson.Write(ctx, conn, map[string]any{"type": "device.hello", "firmware_version": "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	// Frames are handled in order, so the pong means the hello was handled...
	if err := wsjson.Write(ctx, conn, map[string]any{"type": "ping"}); err != nil {
		t.Fatal(err)
	}
	readFrameOfType(t, ctx, conn, "pong")

	deployments, err := model.Query[models.OTADeployment]().WhereEq("device_id", device.ID).Get(appCtx)
	if err != nil || len(deployments) != 1 || deployments[0].Status != models.OTAStatusFailed {
		t.Fatalf("expected one failed deployment, got %+v (%v)", deployments, err)
	}
}

func TestRolloutsDecideAFleetsFirmwareUntilTheyFinish(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	authed := client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin))

	v1 := newRelease(t, ctx, team, "1.0.0", "home")
	v2 := newRelease(t, ctx, team, "2.0.0", "home")
	probe := authed.PostJSON("/api/v1/devices", map[string]any{
		"name": "probe", "fleet": "home", "platform": "esp32", "firmware_version": "1.0.0",
	}).AssertCreated().JSON[deviceCreateResp]().Device
	bench := authed.PostJSON("/api/v1/devices", map[string]any{
		"name": "bench", "fleet": "home", "platform": "esp32", "firmware_version": "0.9.0",
	}).AssertCreated().JSON[deviceCreateResp]().Device
	authed.PatchJSON(fmt.Sprintf("/api/v1/devices/%d", bench.ID), map[string]any{"development": true}).AssertOK()
	authed.PutJSON("/api/v1/fleets/home/firmware", map[string]any{"release_id": v1.ID}).AssertOK()

	rollout := authed.PostJSON("/api/v1/rollouts", map[string]any{
		"release_id": v2.ID, "fleet": "home", "waves": []map[string]any{{"rest": true, "checks": []string{"came_back"}}},
	}).AssertCreated().JSON[rolloutResp]().Rollout
	if members := rollout.Waves[0].Members; len(members) != 1 || members[0].DeviceID != probe.ID {
		t.Fatalf("the rollout should skip the development device: %+v", members)
	}
	authed.PutJSON("/api/v1/fleets/home/firmware", map[string]any{"release_id": v1.ID}).AssertStatus(http.StatusUnprocessableEntity)

	// Mid-rollout, a device on the new release isn't sent back to the fleet's old one.
	installed(t, ctx, team, probe.ID, "2.0.0")
	updated, err := model.Find[models.Device](ctx, probe.ID)
	if err != nil {
		t.Fatal(err)
	}
	if dep, err := actions.SyncDeviceFirmware(ctx, updated); err != nil || dep != nil {
		t.Fatalf("expected no deployment during the rollout, got %+v, %v", dep, err)
	}

	if err := actions.EvaluateRollout(ctx, rollout.ID); err != nil {
		t.Fatal(err)
	}
	fleet := authed.GetJSON("/api/v1/fleets/home").AssertOK().JSON[fleetResp]().Fleet
	if fleet.FirmwareReleaseID == nil || *fleet.FirmwareReleaseID != v2.ID {
		t.Fatalf("expected the finished rollout's release to become the fleet's, got %v", fleet.FirmwareReleaseID)
	}
}

func TestAbortingARolloutPutsTheFleetBackOnItsRelease(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	authed := client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin))

	v1 := newRelease(t, ctx, team, "1.0.0", "home")
	v2 := newRelease(t, ctx, team, "2.0.0", "home")
	probe := authed.PostJSON("/api/v1/devices", map[string]any{
		"name": "probe", "fleet": "home", "platform": "esp32", "firmware_version": "1.0.0",
	}).AssertCreated().JSON[deviceCreateResp]().Device
	authed.PutJSON("/api/v1/fleets/home/firmware", map[string]any{"release_id": v1.ID}).AssertOK()

	rollout := authed.PostJSON("/api/v1/rollouts", map[string]any{
		"release_id": v2.ID, "fleet": "home", "waves": []map[string]any{{"devices": []string{"probe"}, "checks": []string{"manual"}}},
	}).AssertCreated().JSON[rolloutResp]().Rollout
	installed(t, ctx, team, probe.ID, "2.0.0")
	authed.PostJSON(fmt.Sprintf("/api/v1/rollouts/%d/abort", rollout.ID), map[string]any{}).AssertOK()

	latest, err := model.Query[models.OTADeployment]().WhereEq("device_id", probe.ID).OrderByDesc("id").First(ctx)
	if err != nil || latest.ReleaseID != v1.ID || latest.Status != models.OTAStatusPending {
		t.Fatalf("expected the device to be sent back to 1.0.0, got %+v (%v)", latest, err)
	}
}

func TestLockingADeviceToARelease(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	other, _ := newTeam(t, ctx)
	authed := client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin))
	outsider := client.WithToken(newToken(t, ctx, other, models.TokenScopeAdmin))

	v1 := newRelease(t, ctx, team, "1.0.0", "home")
	v2 := newRelease(t, ctx, team, "2.0.0", "home")
	argon := models.FirmwareRelease{TeamID: team.ID, UID: "rel_argon", Version: "9.0.0", Platform: "argon", Fleet: "home", Filename: "fw.bin", StoragePath: "x", SHA256: "0"}
	if err := model.Create(ctx, &argon); err != nil {
		t.Fatal(err)
	}
	probe := authed.PostJSON("/api/v1/devices", map[string]any{
		"name": "probe", "fleet": "home", "platform": "esp32", "firmware_version": "2.0.0",
	}).AssertCreated().JSON[deviceCreateResp]().Device
	authed.PatchJSON(fmt.Sprintf("/api/v1/devices/%d", probe.ID), map[string]any{"development": true}).AssertOK()
	authed.PutJSON("/api/v1/fleets/home/firmware", map[string]any{"release_id": v2.ID}).AssertOK()
	lockURL := fmt.Sprintf("/api/v1/devices/%d/firmware-lock", probe.ID)

	outsider.PutJSON(lockURL, map[string]any{"release_id": v1.ID}).AssertNotFound()
	authed.PutJSON(lockURL, map[string]any{"release_id": argon.ID}).AssertStatus(http.StatusUnprocessableEntity)

	// A lock wins over development, and the device starts installing the locked release.
	locked := authed.PutJSON(lockURL, map[string]any{"release_id": v1.ID}).AssertOK().JSON[struct {
		Device     models.Device         `json:"device"`
		Deployment *models.OTADeployment `json:"deployment"`
	}]()
	if locked.Device.LockedReleaseID == nil || *locked.Device.LockedReleaseID != v1.ID || locked.Deployment == nil || locked.Deployment.ReleaseID != v1.ID {
		t.Fatalf("expected the device locked to and updating to 1.0.0, got %+v", locked)
	}
	authed.PostJSON(fmt.Sprintf("/api/v1/devices/%d/ota", probe.ID), map[string]any{"release_id": v2.ID}).
		AssertStatus(http.StatusUnprocessableEntity)

	// Unlocking withdraws the queued 1.0.0, and the development device keeps its firmware.
	authed.DeleteJSON(lockURL).AssertOK()
	withdrawn, err := model.Find[models.OTADeployment](ctx, locked.Deployment.ID)
	if err != nil || withdrawn.Status != models.OTAStatusFailed {
		t.Fatalf("expected the locked update withdrawn, got %q (%v)", withdrawn.Status, err)
	}
	if n, _ := model.Query[models.OTADeployment]().WhereEq("device_id", probe.ID).WhereEq("status", models.OTAStatusPending).Count(ctx); n != 0 {
		t.Fatalf("expected nothing queued after unlocking a development device, got %d", n)
	}

	// Locking a device a rollout wave is updating takes it out of the wave.
	v3 := newRelease(t, ctx, team, "3.0.0", "home")
	worker := authed.PostJSON("/api/v1/devices", map[string]any{
		"name": "worker", "fleet": "home", "platform": "esp32", "firmware_version": "2.0.0",
	}).AssertCreated().JSON[deviceCreateResp]().Device
	online, _ := model.Find[models.Device](ctx, worker.ID)
	if err := model.Update(ctx, &online, db.Values{"online": true}); err != nil {
		t.Fatal(err)
	}
	rollout := authed.PostJSON("/api/v1/rollouts", map[string]any{
		"release_id": v3.ID, "waves": []map[string]any{{"rest": true, "checks": []string{"manual"}}},
	}).AssertCreated().JSON[rolloutResp]().Rollout
	if deps := deploymentsOf(t, ctx, worker.ID); len(deps) != 1 || deps[0].ReleaseID != v3.ID {
		t.Fatalf("expected the rollout to offer 3.0.0, got %+v", deps)
	}
	authed.PutJSON(fmt.Sprintf("/api/v1/devices/%d/firmware-lock", worker.ID), map[string]any{"release_id": v1.ID}).AssertOK()
	if deps := deploymentsOf(t, ctx, worker.ID); len(deps) != 1 || deps[0].ReleaseID != v1.ID {
		t.Fatalf("expected only the locked 1.0.0 queued, got %+v", deps)
	}
	wave, err := model.Query[models.RolloutWave]().WhereEq("rollout_id", rollout.ID).First(ctx)
	if err != nil || slices.Contains(wave.MemberIDs.V, worker.ID) {
		t.Fatalf("expected the locked device out of the wave, got %v (%v)", wave.MemberIDs.V, err)
	}

	// Renaming the fleet carries its rollout along.
	authed.PatchJSON("/api/v1/fleets/home", map[string]any{"name": "house"}).AssertOK()
	if renamed, _ := model.Find[models.Rollout](ctx, rollout.ID); renamed.Fleet != "house" {
		t.Fatalf("expected the rollout renamed with its fleet, got %q", renamed.Fleet)
	}
}

func TestFleetBoundTokensReachOnlyTheirFleet(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	other, _ := newTeam(t, ctx)
	admin := client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin))

	lab := admin.PostJSON("/api/v1/fleets", map[string]any{"name": "lab"}).AssertCreated().JSON[fleetResp]().Fleet
	admin.PostJSON("/api/v1/fleets", map[string]any{"name": "field"}).AssertCreated()
	theirs := client.WithToken(newToken(t, ctx, other, models.TokenScopeAdmin)).
		PostJSON("/api/v1/fleets", map[string]any{"name": "lab"}).AssertCreated().JSON[fleetResp]().Fleet
	labDevice := admin.PostJSON("/api/v1/devices", map[string]any{"name": "bench", "fleet": "lab"}).
		AssertCreated().JSON[deviceCreateResp]().Device
	fieldDevice := admin.PostJSON("/api/v1/devices", map[string]any{"name": "pole", "fleet": "field"}).
		AssertCreated().JSON[deviceCreateResp]().Device
	labRelease := newRelease(t, ctx, team, "1.0.0", "lab")
	fieldRelease := newRelease(t, ctx, team, "1.0.0", "field")

	admin.PostJSON("/api/v1/tokens", map[string]any{"name": "x", "scope": "fleet", "fleet_id": theirs.ID}).
		AssertStatus(http.StatusUnprocessableEntity)
	admin.PostJSON("/api/v1/tokens", map[string]any{"name": "x", "scope": "admin", "fleet_id": lab.ID}).
		AssertStatus(http.StatusUnprocessableEntity)
	created := admin.PostJSON("/api/v1/tokens", map[string]any{"name": "lab ci", "scope": "fleet", "fleet_id": lab.ID}).
		AssertCreated().JSON[struct {
		Plaintext string `json:"plaintext"`
	}]()
	bound := client.WithToken(created.Plaintext)

	devices := bound.Get("/api/v1/devices").AssertOK().JSON[struct {
		Devices []models.Device `json:"devices"`
	}]().Devices
	if len(devices) != 1 || devices[0].ID != labDevice.ID {
		t.Fatalf("expected only the lab device, got %+v", devices)
	}
	bound.Get(fmt.Sprintf("/api/v1/devices/%d", fieldDevice.ID)).AssertNotFound()
	bound.Get(fmt.Sprintf("/api/v1/releases/%d", fieldRelease.ID)).AssertNotFound()
	bound.Get(fmt.Sprintf("/api/v1/releases/%d", labRelease.ID)).AssertOK()
	listed := bound.Get("/api/v1/fleets").AssertOK().JSON[struct {
		Fleets []models.Fleet `json:"fleets"`
	}]().Fleets
	if len(listed) != 1 || listed[0].Name != "lab" {
		t.Fatalf("expected only the lab fleet listed, got %+v", listed)
	}
	bound.Get("/api/v1/fleets/field").AssertNotFound()
	bound.Get("/api/v1/fleets/lab").AssertOK()

	// It can't leave its fleet or change the team's fleets.
	bound.PostJSON("/api/v1/devices", map[string]any{"name": "x", "fleet": "field"}).AssertForbidden()
	addedResp := bound.PostJSON("/api/v1/devices", map[string]any{"name": "new"}).AssertCreated().JSON[deviceCreateResp]()
	added := addedResp.Device
	if added.Fleet != "lab" {
		t.Fatalf("expected a new device in lab, got %q", added.Fleet)
	}

	// The device token it mints stays in the fleet too.
	admin.PostJSON("/api/v1/events", map[string]any{"name": "secret", "fleet": "field"}).AssertCreated()
	minted := client.WithToken(addedResp.Token).Get("/api/v1/events?prefix=secret").AssertOK().JSON[struct {
		Events []models.DeviceEvent `json:"events"`
	}]().Events
	if len(minted) != 0 {
		t.Fatalf("a device minted by a fleet token read another fleet's events: %+v", minted)
	}
	bound.PatchJSON(fmt.Sprintf("/api/v1/devices/%d", labDevice.ID), map[string]any{"fleet": "field"}).AssertForbidden()
	bound.PostJSON("/api/v1/fleets", map[string]any{"name": "mine"}).AssertForbidden()
	bound.PatchJSON("/api/v1/fleets/lab", map[string]any{"name": "field2"}).AssertForbidden()
	bound.DeleteJSON("/api/v1/fleets/lab").AssertForbidden()
	bound.PostJSON("/api/v1/rollouts", map[string]any{
		"release_id": labRelease.ID, "fleet": "field", "waves": []map[string]any{{"rest": true}},
	}).AssertForbidden()
	bound.PostJSON(fmt.Sprintf("/api/v1/devices/%d/ota", fieldDevice.ID), map[string]any{"release_id": labRelease.ID}).AssertNotFound()

	// Its events land in its fleet, and it reads only its fleet's.
	bound.PostJSON("/api/v1/events", map[string]any{"name": "note", "fleet": "field"}).AssertCreated()
	admin.PostJSON("/api/v1/events", map[string]any{"name": "note", "fleet": "field"}).AssertCreated()
	events := bound.Get("/api/v1/events?prefix=note").AssertOK().JSON[struct {
		Events []models.DeviceEvent `json:"events"`
	}]().Events
	if len(events) != 1 || events[0].Fleet != "lab" {
		t.Fatalf("expected only its own event, in lab, got %+v", events)
	}

	// Fleet ledgers: its own instance only.
	ledger := models.Ledger{TeamID: team.ID, Name: "config", Scope: models.LedgerScopeFleet, Direction: models.LedgerCloudToDevice}
	if err := model.Create(ctx, &ledger); err != nil {
		t.Fatal(err)
	}
	bound.PutJSON("/api/v1/ledgers/config/instances/field", map[string]any{"data": map[string]any{"a": 1}}).AssertForbidden()
	bound.PutJSON("/api/v1/ledgers/config/instances/lab", map[string]any{"data": map[string]any{"a": 1}}).AssertOK()

	// Members and invitations belong to the team.
	members := bound.Get("/api/v1/members").AssertOK().JSON[struct {
		Members []any `json:"members"`
	}]().Members
	if len(members) != 0 {
		t.Fatalf("expected no members for a fleet token, got %d", len(members))
	}

	// Deleting the fleet revokes its tokens.
	admin.DeleteJSON(fmt.Sprintf("/api/v1/devices/%d", labDevice.ID)).AssertNoContent()
	admin.DeleteJSON(fmt.Sprintf("/api/v1/devices/%d", added.ID)).AssertNoContent()
	admin.DeleteJSON("/api/v1/fleets/lab").AssertNoContent()
	bound.Get("/api/v1/devices").AssertUnauthorized()
}

func TestFleetBoundSubscribersHearOnlyTheirFleet(t *testing.T) {
	hub := eventbus.New()
	sub := hub.Register(1, "lab", nil, "")
	hub.Subscribe(sub, "", "field")

	hub.Publish(models.DeviceEvent{TeamID: 1, Name: "x", Fleet: "field"})
	hub.BroadcastPresence(eventbus.PresenceEvent{TeamID: 1, Fleet: "field", DeviceID: 2, Online: true})
	hub.BroadcastOTAStatus(eventbus.OTAStatusEvent{TeamID: 1, Fleet: "field", DeviceID: 2})
	hub.BroadcastInfo(eventbus.InfoEvent{TeamID: 1, Fleet: "field", DeviceID: 2})
	hub.BroadcastDeviceUpdate(eventbus.DeviceUpdate{TeamID: 1, Fleet: "field", DeviceID: 2})
	hub.Publish(models.DeviceEvent{TeamID: 1, Name: "y", Fleet: "lab"})
	hub.BroadcastPresence(eventbus.PresenceEvent{TeamID: 1, Fleet: "lab", DeviceID: 1, Online: true})

	if len(sub.Events) != 1 || len(sub.Presence) != 1 || len(sub.OTAStatus) != 0 || len(sub.Info) != 0 || len(sub.Updates) != 0 {
		t.Fatalf("expected only lab traffic, got events=%d presence=%d ota=%d info=%d updates=%d",
			len(sub.Events), len(sub.Presence), len(sub.OTAStatus), len(sub.Info), len(sub.Updates))
	}
	if ev := <-sub.Events; ev.Fleet != "lab" {
		t.Fatalf("expected the lab event, got %+v", ev)
	}
}

func TestProvisioningQuarantinesNewDevices(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, _ := newTeam(t, ctx)
	admin := client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin))
	lab := admin.PostJSON("/api/v1/fleets", map[string]any{"name": "lab", "platform": "esp32"}).AssertCreated().JSON[fleetResp]().Fleet
	admin.PostJSON("/api/v1/fleets", map[string]any{"name": "field"}).AssertCreated()

	admin.PostJSON("/api/v1/tokens", map[string]any{"name": "k", "scope": "provision"}).AssertStatus(http.StatusUnprocessableEntity)
	key := client.WithToken(admin.PostJSON("/api/v1/tokens", map[string]any{"name": "lab key", "scope": "provision", "fleet_id": lab.ID}).
		AssertCreated().JSON[struct {
		Plaintext string `json:"plaintext"`
	}]().Plaintext)

	// A provisioning key reaches nothing but provisioning.
	key.Get("/api/v1/devices").AssertForbidden()
	key.Get("/api/v1/events").AssertForbidden()

	type provisioned struct {
		Device   models.Device `json:"device"`
		Token    string        `json:"token"`
		Approval string        `json:"approval"`
	}
	first := key.PostJSON("/api/v1/provisions", map[string]any{"hardware_id": "aa:bb:cc", "firmware_version": "1.0.0"}).
		AssertCreated().JSON[provisioned]()
	if first.Approval != models.ApprovalQuarantined || first.Device.Fleet != "lab" || first.Device.Platform != "esp32" || first.Token == "" {
		t.Fatalf("expected a quarantined esp32 device in lab, got %+v", first)
	}
	device := client.WithToken(first.Token)
	device.Get("/api/v1/events").AssertForbidden()

	// The fleet counts it as quarantined, not as one of its devices.
	shown := admin.Get("/api/v1/fleets/lab").AssertOK().JSON[fleetResp]().Fleet
	if shown.DeviceCount != 0 || shown.QuarantinedCount != 1 {
		t.Fatalf("expected 0 devices and 1 quarantined, got %d and %d", shown.DeviceCount, shown.QuarantinedCount)
	}

	approvalURL := fmt.Sprintf("/api/v1/devices/%d/approval", first.Device.ID)
	admin.PutJSON(approvalURL, map[string]any{"approval": "quarantined"}).AssertStatus(http.StatusUnprocessableEntity)
	admin.PutJSON(approvalURL, map[string]any{"approval": "approved"}).AssertOK()
	device.Get("/api/v1/events").AssertOK()

	// Provisioning again replaces its token and quarantines it again.
	again := key.PostJSON("/api/v1/provisions", map[string]any{"hardware_id": "aa:bb:cc"}).AssertCreated().JSON[provisioned]()
	if again.Device.ID != first.Device.ID || again.Approval != models.ApprovalQuarantined {
		t.Fatalf("expected the same device back in quarantine, got %+v", again)
	}
	device.Get("/api/v1/events").AssertUnauthorized()

	// A denied device can't connect or provision again.
	admin.PutJSON(approvalURL, map[string]any{"approval": "denied"}).AssertOK()
	client.WithToken(again.Token).Get("/api/v1/events").AssertForbidden()
	key.PostJSON("/api/v1/provisions", map[string]any{"hardware_id": "aa:bb:cc"}).AssertForbidden()

	// Re-provisioning a known device quarantines it even when the fleet auto-approves.
	admin.PutJSON(approvalURL, map[string]any{"approval": "approved"}).AssertOK()
	admin.PatchJSON("/api/v1/fleets/lab", map[string]any{"auto_approve": true}).AssertOK()
	reclaimed := key.PostJSON("/api/v1/provisions", map[string]any{"hardware_id": "aa:bb:cc"}).AssertCreated().JSON[provisioned]()
	if reclaimed.Approval != models.ApprovalQuarantined {
		t.Fatalf("expected a re-provisioned device back in quarantine, got %q", reclaimed.Approval)
	}
	admin.PatchJSON("/api/v1/fleets/lab", map[string]any{"auto_approve": false}).AssertOK()

	// A device moved to another fleet can't be claimed with this fleet's key.
	admin.PutJSON(approvalURL, map[string]any{"approval": "approved"}).AssertOK()
	admin.PatchJSON(fmt.Sprintf("/api/v1/devices/%d", first.Device.ID), map[string]any{"fleet": "field"}).AssertOK()
	key.PostJSON("/api/v1/provisions", map[string]any{"hardware_id": "aa:bb:cc"}).AssertStatus(http.StatusConflict)

	// An auto-approving fleet lets new devices straight in.
	admin.PatchJSON("/api/v1/fleets/lab", map[string]any{"auto_approve": true}).AssertOK()
	trusted := key.PostJSON("/api/v1/provisions", map[string]any{"hardware_id": "dd:ee:ff"}).AssertCreated().JSON[provisioned]()
	if trusted.Approval != models.ApprovalApproved {
		t.Fatalf("expected an auto-approved device, got %q", trusted.Approval)
	}
	client.WithToken(trusted.Token).Get("/api/v1/events").AssertOK()
}

// An app bound to one fleet, such as Home Assistant, hears devices join,
// change, and leave that fleet, and nothing from other fleets.
func TestAFleetsSubscribersHearDevicesJoinChangeAndLeave(t *testing.T) {
	r := newRig(t)
	created := r.mustAPI(http.MethodPost, "/fleets", map[string]any{"name": "home"}, http.StatusCreated)
	homeID := int64(created["fleet"].(map[string]any)["id"].(float64))
	r.mustAPI(http.MethodPost, "/fleets", map[string]any{"name": "shop"}, http.StatusCreated)

	_, appToken, err := actions.IssueToken(r.app, models.APIToken{TeamID: r.team.ID, Name: "Home Assistant", Scope: models.TokenScopeFleet, FleetID: &homeID})
	if err != nil {
		t.Fatal(err)
	}
	app := r.dial(appToken)
	readFrameOfType(t, r.ctx, app, "connected")
	r.write(app, map[string]any{"type": "subscribe", "prefix": "atom/device/"})
	r.write(app, map[string]any{"type": "ping"})
	readFrameOfType(t, r.ctx, app, "pong")

	expect := func(name, device, fleet string) {
		t.Helper()
		ev := nextEvent(t, r.ctx, app)
		var data map[string]any
		if err := json.Unmarshal([]byte(ev["data"].(string)), &data); err != nil {
			t.Fatalf("event data %v: %v", ev["data"], err)
		}
		if ev["name"] != name || data["name"] != device || data["fleet"] != fleet {
			t.Fatalf("expected %s for %s in %s, got %s %v", name, device, fleet, ev["name"], data)
		}
	}

	r.device("lathe", "shop")
	porch := r.device("porch", "home")
	expect("atom/device/added", "porch", "home")

	path := "/devices/" + strconv.FormatInt(porch.ID, 10)
	r.mustAPI(http.MethodPatch, path, map[string]any{"name": "front porch"}, http.StatusOK)
	expect("atom/device/updated", "front porch", "home")

	r.connect(&porch, map[string]any{"components": []map[string]any{{"name": "Light", "type": "light", "function": "setLight", "states": map[string]string{"power": "on"}}}})
	expect("atom/device/updated", "front porch", "home")

	r.mustAPI(http.MethodPatch, path, map[string]any{"fleet": "shop"}, http.StatusOK)
	expect("atom/device/removed", "front porch", "shop")
	r.connect(&porch, map[string]any{})

	// The move closes the device's socket, which still spoke for the shop...
	r.mustAPI(http.MethodPost, "/fleets/home/devices", map[string]any{"device_ids": []int64{porch.ID}}, http.StatusOK)
	expect("atom/device/added", "front porch", "home")
	closed, cancel := context.WithTimeout(r.ctx, 5*time.Second)
	defer cancel()
	for {
		if _, _, err := porch.Conn.Read(closed); err != nil {
			if closed.Err() != nil {
				t.Fatal("expected moving the device to close its connection")
			}
			break
		}
	}

	// ...so once it reconnects, the home fleet's apps hear its values.
	r.connect(&porch, map[string]any{})
	r.write(porch.Conn, map[string]any{"type": "variable.set", "key": "on", "value": true})
	if update := readFrameOfType(t, r.ctx, app, "device.update"); update["device_id"] != float64(porch.ID) {
		t.Fatalf("expected the moved device's update, got %v", update)
	}

	r.mustAPI(http.MethodDelete, path, nil, http.StatusNoContent)
	expect("atom/device/removed", "front porch", "home")
}
