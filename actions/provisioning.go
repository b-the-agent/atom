package actions

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

var (
	ErrDeviceDenied     = errors.New("this device was denied")
	ErrDeviceOtherFleet = errors.New("this hardware ID belongs to a device in another fleet")
)

// ProvisionInput is what a device reports about itself the first time it
// connects with a fleet's provisioning key.
type ProvisionInput struct {
	HardwareID      string
	Name            string
	Platform        string
	FirmwareVersion string
}

// ProvisionDevice registers a device that brought fleet's provisioning key,
// like a Particle device coming online in a product. A new device waits in
// quarantine unless the fleet auto-approves. A known device that provisions
// again always goes back to quarantine, since anyone holding the key and its
// hardware ID could. The device's token reaches only its fleet.
// It returns the device and its new device token.
func ProvisionDevice(ctx context.Context, fleet models.Fleet, in ProvisionInput) (models.Device, string, error) {
	approval := models.ApprovalQuarantined
	if fleet.AutoApprove {
		approval = models.ApprovalApproved
	}

	var device models.Device
	var plaintext string
	change := DeviceUpdated
	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := model.Query[models.Device]().
			WhereEq("team_id", fleet.TeamID).
			WhereEq("hardware_id", in.HardwareID).
			First(ctx)
		switch {
		case err == nil:
			if existing.Approval == models.ApprovalDenied {
				return ErrDeviceDenied
			}
			if existing.Fleet != fleet.Name {
				return ErrDeviceOtherFleet
			}
			if _, err := model.Query[models.APIToken]().WhereEq("device_id", existing.ID).Delete(ctx); err != nil {
				return fmt.Errorf("revoke old device tokens: %w", err)
			}
			approval = models.ApprovalQuarantined
			if err := model.Update(ctx, &existing, db.Values{"approval": approval}); err != nil {
				return fmt.Errorf("requarantine device: %w", err)
			}
			device = existing
		case db.IsNotFound(err):
			uid, err := GenerateDeviceUID()
			if err != nil {
				return err
			}
			device = models.Device{
				TeamID:          fleet.TeamID,
				UID:             uid,
				Name:            cmp.Or(in.Name, in.HardwareID),
				Fleet:           fleet.Name,
				Platform:        cmp.Or(in.Platform, fleet.Platform, "generic"),
				FirmwareVersion: cmp.Or(in.FirmwareVersion, "0.0.0"),
				Approval:        approval,
				HardwareID:      &in.HardwareID,
				FunctionsJSON:   "[]",
				MetadataJSON:    "{}",
				TagsJSON:        "[]",
			}
			if err := model.Create(ctx, &device); err != nil {
				return fmt.Errorf("create provisioned device: %w", err)
			}
			change = DeviceAdded
		default:
			return fmt.Errorf("find provisioned device: %w", err)
		}

		_, plaintext, err = IssueToken(ctx, models.APIToken{
			TeamID:   fleet.TeamID,
			Name:     device.Name + " device token",
			Scope:    models.TokenScopeDevice,
			DeviceID: &device.ID,
			FleetID:  &fleet.ID,
		})

		return err
	})
	if err != nil {
		return models.Device{}, "", err
	}

	PublishSystemEvent(ctx, device, "device/provisioned", approval)
	PublishDeviceChange(ctx, device, change, "")

	return device, plaintext, nil
}

// SetDeviceApproval approves a quarantined or denied device, or denies one.
// A denied device keeps its token but can't connect, and can't provision again
// until someone approves or deletes it.
func SetDeviceApproval(ctx context.Context, device *models.Device, approval string) error {
	if err := model.Update(ctx, device, db.Values{"approval": approval}); err != nil {
		return fmt.Errorf("set device approval: %w", err)
	}
	PublishSystemEvent(ctx, *device, "device/"+approval, "")
	PublishDeviceChange(ctx, *device, DeviceUpdated, "")

	return nil
}
