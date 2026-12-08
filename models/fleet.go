package models

import "time"

// DefaultFleet is where devices and releases go when no fleet is named.
const DefaultFleet = "default"

// FleetNamePattern keeps slashes out of fleet names, which appear in URLs.
const FleetNamePattern = `^[^/]+$`

// Fleet groups a team's devices like a Particle Product: they share a
// platform, firmware releases, and the firmware every device should run.
// Devices and releases name their fleet by Name.
type Fleet struct {
	ID          int64  `json:"id"`
	TeamID      int64  `json:"team_id"`
	Name        string `json:"name"`
	Description string `json:"description" db:",default"`
	Platform    string `json:"platform" db:",default"`
	// FirmwareReleaseID is the release every non-development device is kept on.
	FirmwareReleaseID *int64 `json:"firmware_release_id"`
	// AutoApprove lets devices that provision themselves in without quarantine.
	AutoApprove bool      `json:"auto_approve" db:",default"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	FirmwareRelease *FirmwareRelease `json:"firmware_release,omitzero" model:"belongs_to"`

	DeviceCount   int `json:"device_count" db:"-"`
	OnlineCount   int `json:"online_count" db:"-"`
	UpToDateCount int `json:"up_to_date_count" db:"-"`
	// DevelopmentCount and LockedCount are the devices that don't follow the released firmware.
	DevelopmentCount int `json:"development_count" db:"-"`
	LockedCount      int `json:"locked_count" db:"-"`
	// QuarantinedCount devices provisioned themselves and wait for approval.
	QuarantinedCount int `json:"quarantined_count" db:"-"`
}

// Tally fills the device counts from the fleet's devices.
func (f *Fleet) Tally(devices []Device) {
	f.DeviceCount, f.OnlineCount, f.UpToDateCount, f.DevelopmentCount, f.LockedCount, f.QuarantinedCount = 0, 0, 0, 0, 0, 0
	for _, d := range devices {
		if d.Fleet != f.Name {
			continue
		}
		if d.Approval == ApprovalQuarantined {
			f.QuarantinedCount++
		}
		if !d.Approved() {
			continue
		}
		f.DeviceCount++
		if d.Online {
			f.OnlineCount++
		}
		switch {
		case d.LockedReleaseID != nil:
			f.LockedCount++
		case d.Development:
			f.DevelopmentCount++
		case f.FirmwareRelease != nil && d.FirmwareVersion == f.FirmwareRelease.Version:
			f.UpToDateCount++
		}
	}
}
