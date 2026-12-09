package actions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/eventbus"
	"app/models"
	"app/services"
)

var (
	ErrInvalidOTAStatus     = errors.New("invalid ota status")
	ErrDeploymentDeviceDiff = errors.New("deployment does not belong to device")
)

func GenerateReleaseUID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate release uid: %w", err)
	}

	return "rel_" + hex.EncodeToString(b[:]), nil
}

func GenerateOTADeploymentUID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate ota deployment uid: %w", err)
	}

	return "ota_" + hex.EncodeToString(b[:]), nil
}

func OTAUpdateURL(releaseID int64) string {
	return fmt.Sprintf("/api/v1/releases/%d/binary", releaseID)
}

func HydrateDeployments(ctx context.Context, deployments []models.OTADeployment) error {
	if len(deployments) == 0 {
		return nil
	}

	releaseIDSet := make(map[int64]struct{}, len(deployments))
	deviceIDSet := make(map[int64]struct{}, len(deployments))
	for _, d := range deployments {
		releaseIDSet[d.ReleaseID] = struct{}{}
		deviceIDSet[d.DeviceID] = struct{}{}
	}

	releaseIDs := make([]int64, 0, len(releaseIDSet))
	for id := range releaseIDSet {
		releaseIDs = append(releaseIDs, id)
	}
	deviceIDs := make([]int64, 0, len(deviceIDSet))
	for id := range deviceIDSet {
		deviceIDs = append(deviceIDs, id)
	}

	releases, err := model.Query[models.FirmwareRelease]().WhereIn("id", releaseIDs).Get(ctx)
	if err != nil {
		return fmt.Errorf("load releases for deployments: %w", err)
	}
	releaseByID := make(map[int64]models.FirmwareRelease, len(releases))
	for _, rel := range releases {
		releaseByID[rel.ID] = rel
	}

	devices, err := model.Query[models.Device]().WhereIn("id", deviceIDs).Get(ctx)
	if err != nil {
		return fmt.Errorf("load devices for deployments: %w", err)
	}
	deviceByID := make(map[int64]models.Device, len(devices))
	for _, dev := range devices {
		deviceByID[dev.ID] = dev
	}

	for i := range deployments {
		if rel, ok := releaseByID[deployments[i].ReleaseID]; ok {
			deployments[i].ReleaseVersion = rel.Version
		}
		if dev, ok := deviceByID[deployments[i].DeviceID]; ok {
			deployments[i].DeviceName = dev.Name
			deployments[i].DeviceUID = dev.UID
		}
	}

	return nil
}

// CreateOTADeployment queues release for device. A forced deployment installs
// even while the device has updates disabled. waveID ties the deployment to the
// rollout wave that offered it, or is nil for a direct deploy.
func CreateOTADeployment(ctx context.Context, device models.Device, release models.FirmwareRelease, force bool, waveID *int64) (models.OTADeployment, bool, error) {
	uid, err := GenerateOTADeploymentUID()
	if err != nil {
		return models.OTADeployment{}, false, err
	}

	dep := models.OTADeployment{
		TeamID:        device.TeamID,
		UID:           uid,
		ReleaseID:     release.ID,
		DeviceID:      device.ID,
		RolloutWaveID: waveID,
		Status:        models.OTAStatusPending,
		Progress:      0,
		Force:         force,
	}
	if err := model.Create(ctx, &dep); err != nil {
		return models.OTADeployment{}, false, fmt.Errorf("create ota deployment: %w", err)
	}

	dep.ReleaseVersion = release.Version
	dep.DeviceName = device.Name
	dep.DeviceUID = device.UID

	dispatched := services.From(ctx).Bus.SendOTAUpdate(device.ID, eventbus.OTAUpdate{
		DeploymentID: dep.ID,
		Version:      release.Version,
		URL:          OTAUpdateURL(release.ID),
		SHA256:       release.SHA256,
		SizeBytes:    release.SizeBytes,
		Force:        force,
		Traceparent:  eventbus.Traceparent(ctx),
	})

	return dep, dispatched, nil
}

func UpdateOTADeploymentStatus(
	ctx context.Context,
	teamID int64,
	deploymentID int64,
	device *models.Device,
	status string,
	progress int,
	errMsg string,
) (models.OTADeployment, error) {
	if !models.IsValidOTAStatus(status) || status == models.OTAStatusPending {
		return models.OTADeployment{}, ErrInvalidOTAStatus
	}

	dep, err := model.Query[models.OTADeployment]().WhereEq("team_id", teamID).Find(ctx, deploymentID)
	if err != nil {
		return models.OTADeployment{}, fmt.Errorf("find ota deployment: %w", err)
	}
	if device != nil && dep.DeviceID != device.ID {
		return models.OTADeployment{}, ErrDeploymentDeviceDiff
	}

	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}
	if status == models.OTAStatusSucceeded && progress == 0 {
		progress = 100
	}

	now := date.Now(ctx)
	updates := db.Values{
		"status":        status,
		"progress":      progress,
		"error_message": errMsg,
	}
	if dep.StartedAt == nil {
		updates["started_at"] = &now
	}
	if status == models.OTAStatusSucceeded || status == models.OTAStatusFailed {
		updates["completed_at"] = &now
	}

	previousStatus := dep.Status
	if err := model.Update(ctx, &dep, updates); err != nil {
		return models.OTADeployment{}, fmt.Errorf("update ota deployment: %w", err)
	}

	sourceName := "ota"
	fleet := "default"
	if device == nil {
		if d, err := model.Find[models.Device](ctx, dep.DeviceID); err == nil {
			device = &d
		}
	}
	if device != nil {
		sourceName = device.Name
		fleet = device.Fleet
		if flash := flashStatus(previousStatus, status); flash != "" {
			PublishSystemEvent(ctx, *device, "flash/status", flash)
		}
		if previousStatus != status && (status == models.OTAStatusSucceeded || status == models.OTAStatusFailed) {
			kind := models.WebhookOTACompleted
			if status == models.OTAStatusFailed {
				kind = models.WebhookOTAFailed
			}
			Notify(ctx, Notice{TeamID: dep.TeamID, Type: kind, Fleet: device.Fleet, DeviceID: &device.ID, Subject: DeviceSubject(*device),
				Data: deviceData(*device, map[string]any{"deployment_id": dep.ID, "release_id": dep.ReleaseID, "error": errMsg})})
		}
	}

	payload, _ := json.Marshal(map[string]any{
		"deployment_id": dep.ID,
		"release_id":    dep.ReleaseID,
		"status":        status,
		"progress":      progress,
		"error":         errMsg,
	})
	sourceDeviceID := dep.DeviceID
	_, _ = PublishEvent(ctx, PublishEventInput{
		TeamID:         dep.TeamID,
		Name:           "device/ota",
		Data:           string(payload),
		SourceDeviceID: &sourceDeviceID,
		SourceName:     sourceName,
		Fleet:          fleet,
	})

	services.From(ctx).Bus.BroadcastOTAStatus(eventbus.OTAStatusEvent{
		Fleet:        fleet,
		TeamID:       dep.TeamID,
		DeploymentID: dep.ID,
		DeviceID:     dep.DeviceID,
		ReleaseID:    dep.ReleaseID,
		Status:       status,
		Progress:     progress,
		Error:        errMsg,
	})

	return dep, nil
}

func HandleDeviceHelloOTA(ctx context.Context, device *models.Device, firmwareVersion string) {
	if device == nil {
		return
	}

	if firmwareVersion != "" {
		// Any in-flight status counts: an ESP8266 closes its socket to free heap for the download,
		// so it never gets to report "rebooting".
		inFlight, err := model.Query[models.OTADeployment]().
			WhereEq("device_id", device.ID).
			WhereIn("status", []string{models.OTAStatusDownloading, models.OTAStatusStaged, models.OTAStatusFlashing, models.OTAStatusRebooting}).
			OrderByDesc("id").
			Get(ctx)
		if err == nil {
			for _, dep := range inFlight {
				rel, err := model.Find[models.FirmwareRelease](ctx, dep.ReleaseID)
				if err != nil {
					continue
				}
				if rel.Version == firmwareVersion {
					_, _ = UpdateOTADeploymentStatus(ctx, device.TeamID, dep.ID, device, models.OTAStatusSucceeded, 100, "")
					continue
				}
				// A device that restarts on other firmware can't report the failure itself.
				// A staged update waits on the old firmware by design, and a device
				// that is still downloading may only have reconnected its socket.
				if dep.Status == models.OTAStatusStaged || dep.Status == models.OTAStatusDownloading {
					continue
				}
				msg := fmt.Sprintf("device restarted on v%s instead of v%s", firmwareVersion, rel.Version)
				_, _ = UpdateOTADeploymentStatus(ctx, device.TeamID, dep.ID, device, models.OTAStatusFailed, dep.Progress, msg)
			}
		}
	}

	// A deferred update is offered again: the device forgets it when it reboots.
	candidates, err := model.Query[models.OTADeployment]().
		WhereEq("device_id", device.ID).
		WhereIn("status", []string{models.OTAStatusPending, models.OTAStatusDeferred}).
		OrderByDesc("id").
		Get(ctx)
	if err != nil {
		return
	}
	i := slices.IndexFunc(candidates, func(dep models.OTADeployment) bool { return rolloutOffers(ctx, dep) })
	if i < 0 {
		return
	}
	pending := candidates[i]

	rel, err := model.Find[models.FirmwareRelease](ctx, pending.ReleaseID)
	if err != nil {
		return
	}

	services.From(ctx).Bus.SendOTAUpdate(device.ID, eventbus.OTAUpdate{
		DeploymentID: pending.ID,
		Version:      rel.Version,
		URL:          OTAUpdateURL(rel.ID),
		SHA256:       rel.SHA256,
		SizeBytes:    rel.SizeBytes,
		Force:        pending.Force,
		Traceparent:  eventbus.Traceparent(ctx),
	})
}

// flashStatus is the atom/flash/status value for a status change, like
// Particle's spark/flash/status: started, success, or failed.
func flashStatus(previous, status string) string {
	switch {
	case status == models.OTAStatusDownloading && previous != models.OTAStatusDownloading:
		return "started"
	case status == models.OTAStatusSucceeded && previous != models.OTAStatusSucceeded:
		return "success"
	case status == models.OTAStatusFailed && previous != models.OTAStatusFailed:
		return "failed"
	default:
		return ""
	}
}

// rolloutOffers reports whether a deployment may still go out: a rollout that
// halted or was aborted stops offering its release to devices that come online,
// while a completed one keeps offering it to the devices it reached.
func rolloutOffers(ctx context.Context, dep models.OTADeployment) bool {
	if dep.RolloutWaveID == nil {
		return true
	}
	wave, err := model.Find[models.RolloutWave](ctx, *dep.RolloutWaveID)
	if err != nil {
		return true
	}
	rollout, err := model.Find[models.Rollout](ctx, wave.RolloutID)
	if err != nil {
		return true
	}
	return rollout.Status != models.RolloutStatusHalted && rollout.Status != models.RolloutStatusAborted
}

// ApplyOTADeployment asks a device to install an update it has staged now,
// regardless of its update policy.
func ApplyOTADeployment(ctx context.Context, dep models.OTADeployment) bool {
	return services.From(ctx).Bus.SendOTAApply(dep.DeviceID, dep.ID)
}

// MaxOTAChunk caps one ota.chunk reply. Devices without a second TLS session
// for an HTTP download, such as a Xenon behind its Argon gateway, fetch their
// image this way over the socket they already have.
const MaxOTAChunk = 4096

// ReadOTAChunk returns up to length bytes of a deployment's firmware image
// from offset, and the image's total size. The deployment must be the device's own.
func ReadOTAChunk(ctx context.Context, teamID int64, device models.Device, deploymentID, offset int64, length int) ([]byte, int64, error) {
	dep, err := model.Query[models.OTADeployment]().WhereEq("team_id", teamID).Find(ctx, deploymentID)
	if err != nil {
		return nil, 0, fmt.Errorf("find ota deployment: %w", err)
	}
	if dep.DeviceID != device.ID {
		return nil, 0, ErrDeploymentDeviceDiff
	}
	release, err := model.Query[models.FirmwareRelease]().WhereEq("team_id", teamID).Find(ctx, dep.ReleaseID)
	if err != nil {
		return nil, 0, fmt.Errorf("find release: %w", err)
	}
	if offset < 0 || offset > release.SizeBytes {
		return nil, release.SizeBytes, errors.New("offset is outside the image")
	}
	length = min(max(length, 0), MaxOTAChunk, int(release.SizeBytes-offset))

	file, err := storage.Use("local").ReadStream(ctx, release.StoragePath)
	if err != nil {
		return nil, release.SizeBytes, fmt.Errorf("open release: %w", err)
	}
	defer file.Close()
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, release.SizeBytes, fmt.Errorf("seek release: %w", err)
	}
	chunk := make([]byte, length)
	if _, err := io.ReadFull(file, chunk); err != nil {
		return nil, release.SizeBytes, fmt.Errorf("read release: %w", err)
	}
	return chunk, release.SizeBytes, nil
}
