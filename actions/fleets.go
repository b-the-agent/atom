package actions

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

var (
	ErrFleetHasDevices   = errors.New("move or delete this fleet's devices first")
	ErrFleetPlatform     = errors.New("this release is built for a different platform than the fleet")
	ErrFleetRolloutGoing = errors.New("a rollout is in progress in this fleet; let it finish or abort it first")
	ErrDevicePlatform    = errors.New("this release is built for a different platform than the device")
)

var activeOTAStatuses = []string{
	models.OTAStatusPending,
	models.OTAStatusDeferred,
	models.OTAStatusDownloading,
	models.OTAStatusStaged,
	models.OTAStatusFlashing,
	models.OTAStatusRebooting,
}

// rolloutGoverns reports whether a rollout that hasn't finished is offering a
// release to fleet, which then decides what its devices run instead of the
// fleet's released firmware.
func rolloutGoverns(ctx context.Context, teamID int64, fleet string) (bool, error) {
	going, err := model.Query[models.Rollout]().
		WhereEq("team_id", teamID).
		WhereEq("fleet", fleet).
		WhereIn("status", []string{models.RolloutStatusRunning, models.RolloutStatusWaiting, models.RolloutStatusHalted}).
		Exists(ctx)
	if err != nil {
		return false, fmt.Errorf("check fleet rollouts: %w", err)
	}

	return going, nil
}

// EnsureFleet returns the team's fleet called name, creating it the first time
// a device or release names it.
func EnsureFleet(ctx context.Context, teamID int64, name string) (models.Fleet, error) {
	if name == "" {
		name = models.DefaultFleet
	}

	fleet, _, err := model.FirstOrCreate[models.Fleet](ctx, db.Values{"team_id": teamID, "name": name}, nil)
	if err != nil {
		return models.Fleet{}, fmt.Errorf("ensure fleet %q: %w", name, err)
	}

	return fleet, nil
}

// LoadFleets returns the team's fleets with their released firmware and device counts.
func LoadFleets(ctx context.Context, teamID int64) ([]models.Fleet, error) {
	fleets, err := model.Query[models.Fleet]().WhereEq("team_id", teamID).With("firmware_release").OrderBy("name").Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("load fleets: %w", err)
	}

	devices, err := model.Query[models.Device]().WhereEq("team_id", teamID).Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("load fleet devices: %w", err)
	}

	for i := range fleets {
		fleets[i].Tally(devices)
	}

	return fleets, nil
}

// RenameFleet renames fleet and everything that names it: its devices, its
// releases, and its fleet-scoped ledger instances.
func RenameFleet(ctx context.Context, fleet *models.Fleet, name string) error {
	if name == fleet.Name {
		return nil
	}
	previous := fleet.Name

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Update(ctx, fleet, db.Values{"name": name}); err != nil {
			return fmt.Errorf("rename fleet: %w", err)
		}
		for _, table := range []string{"devices", "firmware_releases", "rollouts"} {
			_, err := db.Table(table).WhereEq("team_id", fleet.TeamID).WhereEq("fleet", previous).Update(ctx, db.Values{"fleet": name})
			if err != nil {
				return fmt.Errorf("rename fleet on %s: %w", table, err)
			}
		}

		_, err := db.Table("ledger_instances").
			WhereIn("ledger_id", fleetLedgers(fleet.TeamID)).
			WhereEq("scope_value", previous).
			Update(ctx, db.Values{"scope_value": name})
		if err != nil {
			return fmt.Errorf("rename fleet ledger instances: %w", err)
		}

		return nil
	})
}

func fleetLedgers(teamID int64) *db.Query {
	return db.Table("ledgers").Select("id").WhereEq("team_id", teamID).WhereEq("scope", models.LedgerScopeFleet)
}

// DeleteFleet deletes a fleet without devices. Its releases move to the default fleet.
func DeleteFleet(ctx context.Context, fleet models.Fleet) error {
	hasDevices, err := model.Query[models.Device]().WhereEq("team_id", fleet.TeamID).WhereEq("fleet", fleet.Name).Exists(ctx)
	if err != nil {
		return fmt.Errorf("check fleet devices: %w", err)
	}
	if hasDevices {
		return ErrFleetHasDevices
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Delete(ctx, &fleet); err != nil {
			return fmt.Errorf("delete fleet: %w", err)
		}
		_, err := db.Table("ledger_instances").
			WhereIn("ledger_id", fleetLedgers(fleet.TeamID)).
			WhereEq("scope_value", fleet.Name).
			Delete(ctx)
		if err != nil {
			return fmt.Errorf("delete fleet ledger instances: %w", err)
		}
		if fleet.Name == models.DefaultFleet {
			return nil
		}
		if _, err := EnsureFleet(ctx, fleet.TeamID, models.DefaultFleet); err != nil {
			return err
		}
		_, err = db.Table("firmware_releases").
			WhereEq("team_id", fleet.TeamID).
			WhereEq("fleet", fleet.Name).
			Update(ctx, db.Values{"fleet": models.DefaultFleet})

		return err
	})
}

// ReleaseFleetFirmware makes release the firmware fleet's devices run, like
// releasing product firmware on Particle, and starts updating the devices that
// aren't on it yet.
func ReleaseFleetFirmware(ctx context.Context, fleet *models.Fleet, release models.FirmwareRelease) ([]models.OTADeployment, error) {
	if fleet.Platform != "" && !platformMatches(fleet.Platform, release.Platform) {
		return nil, ErrFleetPlatform
	}
	going, err := rolloutGoverns(ctx, fleet.TeamID, fleet.Name)
	if err != nil {
		return nil, err
	}
	if going {
		return nil, ErrFleetRolloutGoing
	}

	if err := model.Update(ctx, fleet, db.Values{"firmware_release_id": &release.ID}); err != nil {
		return nil, fmt.Errorf("release fleet firmware: %w", err)
	}
	fleet.FirmwareRelease = &release

	return ApplyFleetFirmware(ctx, *fleet)
}

// ApplyFleetFirmware queues fleet's released firmware for each of its devices
// that should run it and doesn't.
func ApplyFleetFirmware(ctx context.Context, fleet models.Fleet) ([]models.OTADeployment, error) {
	devices, err := model.Query[models.Device]().
		WhereEq("team_id", fleet.TeamID).
		WhereEq("fleet", fleet.Name).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("load fleet devices: %w", err)
	}

	deployments := make([]models.OTADeployment, 0)
	for _, device := range devices {
		dep, err := SyncDeviceFirmware(ctx, device)
		if err != nil {
			return deployments, err
		}
		if dep != nil {
			deployments = append(deployments, *dep)
		}
	}

	return deployments, nil
}

// PromoteRolloutRelease makes a completed rollout's release its fleet's
// released firmware, so devices that join later get it too.
func PromoteRolloutRelease(ctx context.Context, rollout models.Rollout) error {
	fleet, err := EnsureFleet(ctx, rollout.TeamID, rollout.Fleet)
	if err != nil {
		return err
	}

	return model.Update(ctx, &fleet, db.Values{"firmware_release_id": &rollout.ReleaseID})
}

// ResumeFleetFirmware puts an aborted rollout's fleet back on its released
// firmware, if it has one.
func ResumeFleetFirmware(ctx context.Context, rollout models.Rollout) error {
	fleet, err := model.Query[models.Fleet]().WhereEq("team_id", rollout.TeamID).WhereEq("name", rollout.Fleet).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = ApplyFleetFirmware(ctx, fleet)

	return err
}

// UnreleaseFleetFirmware stops keeping fleet's devices on one release.
// Updates already queued still install.
func UnreleaseFleetFirmware(ctx context.Context, fleet *models.Fleet) error {
	if err := model.Update(ctx, fleet, db.Values{"firmware_release_id": (*int64)(nil)}); err != nil {
		return fmt.Errorf("unrelease fleet firmware: %w", err)
	}
	fleet.FirmwareRelease = nil

	return nil
}

// SyncDeviceFirmware queues the firmware device should run when it doesn't run
// it, as when it connects or joins a fleet. Nothing is queued while a rollout
// is offering a release to its fleet.
func SyncDeviceFirmware(ctx context.Context, device models.Device) (*models.OTADeployment, error) {
	if !device.Approved() {
		return nil, nil
	}
	release, err := TargetRelease(ctx, device)
	if err != nil || release == nil {
		return nil, err
	}
	if device.LockedReleaseID == nil {
		going, err := rolloutGoverns(ctx, device.TeamID, device.Fleet)
		if err != nil || going {
			return nil, err
		}
	}

	return deployTargetRelease(ctx, device, *release)
}

// TargetRelease is the release device should run: the one it is locked to,
// else its fleet's released firmware, or none for a development device.
func TargetRelease(ctx context.Context, device models.Device) (*models.FirmwareRelease, error) {
	if device.LockedReleaseID != nil {
		release, err := model.Find[models.FirmwareRelease](ctx, *device.LockedReleaseID)
		if err != nil {
			return nil, fmt.Errorf("load locked release: %w", err)
		}

		return &release, nil
	}
	if device.Development {
		return nil, nil
	}

	fleet, err := model.Query[models.Fleet]().
		WhereEq("team_id", device.TeamID).
		WhereEq("name", device.Fleet).
		With("firmware_release").
		First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load device fleet: %w", err)
	}

	return fleet.FirmwareRelease, nil
}

func deployTargetRelease(ctx context.Context, device models.Device, release models.FirmwareRelease) (*models.OTADeployment, error) {
	if device.FirmwareVersion == release.Version || !platformMatches(device.Platform, release.Platform) {
		return nil, nil
	}

	busy, err := model.Query[models.OTADeployment]().
		WhereEq("device_id", device.ID).
		WhereIn("status", activeOTAStatuses).
		Exists(ctx)
	if err != nil {
		return nil, fmt.Errorf("check active deployments: %w", err)
	}
	if busy {
		return nil, nil
	}

	// When the device's last update was this release and it started, it failed or
	// the build reports another version, so it isn't flashed again in a loop...
	latest, err := model.Query[models.OTADeployment]().WhereEq("device_id", device.ID).OrderByDesc("id").First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, fmt.Errorf("load latest deployment: %w", err)
	}
	if err == nil && latest.ReleaseID == release.ID && latest.StartedAt != nil {
		return nil, nil
	}

	dep, _, err := CreateOTADeployment(ctx, device, release, false, nil)
	if err != nil {
		return nil, err
	}

	return &dep, nil
}

// WithdrawTargetFirmware cancels device's queued update to the release it
// should run, before that changes: it becomes a development device, leaves
// its fleet, or is locked or unlocked.
func WithdrawTargetFirmware(ctx context.Context, device models.Device) error {
	release, err := TargetRelease(ctx, device)
	if err != nil || release == nil {
		return err
	}

	_, err = db.Table("ota_deployments").
		WhereEq("device_id", device.ID).
		WhereEq("release_id", release.ID).
		WhereNull("rollout_wave_id").
		WhereIn("status", []string{models.OTAStatusPending, models.OTAStatusDeferred}).
		Update(ctx, db.Values{"status": models.OTAStatusFailed, "error_message": "withdrawn: the device no longer follows this release"})
	if err != nil {
		return fmt.Errorf("withdraw target firmware: %w", err)
	}

	return nil
}

// LockDeviceFirmware pins device to release and starts updating it, like
// Particle's "lock and flash now". A nil release unlocks it, and it follows its
// fleet again.
func LockDeviceFirmware(ctx context.Context, device *models.Device, release *models.FirmwareRelease) (*models.OTADeployment, error) {
	if release != nil && !platformMatches(device.Platform, release.Platform) {
		return nil, ErrDevicePlatform
	}
	if err := WithdrawTargetFirmware(ctx, *device); err != nil {
		return nil, err
	}
	if release != nil {
		if err := withdrawOtherUpdates(ctx, device.ID, release.ID); err != nil {
			return nil, err
		}
	}

	var releaseID *int64
	if release != nil {
		releaseID = &release.ID
	}
	if err := model.Update(ctx, device, db.Values{"locked_release_id": releaseID}); err != nil {
		return nil, fmt.Errorf("lock device firmware: %w", err)
	}

	return SyncDeviceFirmware(ctx, *device)
}

// withdrawOtherUpdates cancels device's queued updates to any release but
// releaseID, so a lock wins over a manual flash, a fleet deploy, or a rollout
// wave already under way. The device leaves the wave instead of counting as
// one of its failures.
func withdrawOtherUpdates(ctx context.Context, deviceID, releaseID int64) error {
	queued, err := model.Query[models.OTADeployment]().
		WhereEq("device_id", deviceID).
		WhereNe("release_id", releaseID).
		WhereIn("status", []string{models.OTAStatusPending, models.OTAStatusDeferred}).
		Get(ctx)
	if err != nil {
		return fmt.Errorf("load queued updates: %w", err)
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		for _, dep := range queued {
			if dep.RolloutWaveID == nil {
				err := model.Update(ctx, &dep, db.Values{"status": models.OTAStatusFailed, "error_message": "withdrawn: the device was locked to another release"})
				if err != nil {
					return fmt.Errorf("withdraw update: %w", err)
				}
				continue
			}

			wave, err := model.Find[models.RolloutWave](ctx, *dep.RolloutWaveID)
			if err != nil {
				return fmt.Errorf("load rollout wave: %w", err)
			}
			members := slices.DeleteFunc(slices.Clone(wave.MemberIDs.V), func(id int64) bool { return id == deviceID })
			if err := model.Update(ctx, &wave, db.Values{"member_ids_json": db.NewJSON(members)}); err != nil {
				return fmt.Errorf("drop device from rollout wave: %w", err)
			}
			if err := model.Delete(ctx, &dep); err != nil {
				return fmt.Errorf("withdraw rollout update: %w", err)
			}
		}

		return nil
	})
}
