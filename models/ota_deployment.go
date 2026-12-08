package models

import "time"

const (
	OTAStatusPending = "pending"
	// The device has updates disabled and installs once they are enabled again.
	OTAStatusDeferred    = "deferred"
	OTAStatusDownloading = "downloading"
	OTAStatusFlashing    = "flashing"
	// OTAStatusStaged means the device downloaded and verified the update and
	// waits for its own update policy, such as idle or an acknowledgement.
	OTAStatusStaged    = "staged"
	OTAStatusRebooting = "rebooting"
	OTAStatusSucceeded = "succeeded"
	OTAStatusFailed    = "failed"
)

type OTADeployment struct {
	ID            int64      `json:"id"`
	TeamID        int64      `json:"team_id"`
	UID           string     `json:"uid"`
	ReleaseID     int64      `json:"release_id"`
	DeviceID      int64      `json:"device_id"`
	RolloutWaveID *int64     `json:"rollout_wave_id"`
	Status        string     `json:"status" db:",default"`
	Progress      int        `json:"progress" db:",default"`
	Force         bool       `json:"force" db:",default"`
	ErrorMessage  string     `json:"error_message" db:",default"`
	StartedAt     *time.Time `json:"started_at"`
	CompletedAt   *time.Time `json:"completed_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	ReleaseVersion string `json:"release_version,omitempty" db:"-"`
	DeviceName     string `json:"device_name,omitempty" db:"-"`
	DeviceUID      string `json:"device_uid,omitempty" db:"-"`
}

func (OTADeployment) TableName() string {
	return "ota_deployments"
}

func IsValidOTAStatus(status string) bool {
	switch status {
	case OTAStatusPending, OTAStatusDeferred, OTAStatusDownloading, OTAStatusStaged, OTAStatusFlashing, OTAStatusRebooting, OTAStatusSucceeded, OTAStatusFailed:
		return true
	default:
		return false
	}
}
