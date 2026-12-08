package models

import (
	"time"

	"go.laravel.com/db"
)

const (
	RolloutStatusRunning   = "running"
	RolloutStatusWaiting   = "waiting"
	RolloutStatusHalted    = "halted"
	RolloutStatusCompleted = "completed"
	RolloutStatusAborted   = "aborted"
)

const (
	WaveStatusPending    = "pending"
	WaveStatusInstalling = "installing"
	WaveStatusSoaking    = "soaking"
	WaveStatusWaiting    = "waiting"
	WaveStatusPassed     = "passed"
	WaveStatusFailed     = "failed"
)

// A Rollout offers one release to a fleet in waves, starting each wave only
// after the one before it passes its checks.
type Rollout struct {
	ID           int64      `json:"id"`
	TeamID       int64      `json:"team_id"`
	UID          string     `json:"uid"`
	ReleaseID    int64      `json:"release_id"`
	Fleet        string     `json:"fleet"`
	Status       string     `json:"status" db:",default"`
	CurrentWave  int        `json:"current_wave" db:",default"`
	HaltedReason string     `json:"halted_reason" db:",default"`
	CreatedBy    string     `json:"created_by" db:",default"`
	FinishedAt   *time.Time `json:"finished_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`

	ReleaseVersion string        `json:"release_version,omitempty" db:"-"`
	Waves          []RolloutWave `json:"waves,omitempty" db:"-"`
}

func (Rollout) TableName() string {
	return "rollouts"
}

// Active reports whether the rollout may still offer its release to devices.
func (r Rollout) Active() bool {
	return r.Status == RolloutStatusRunning || r.Status == RolloutStatusWaiting
}

type RolloutWave struct {
	ID                    int64                  `json:"id"`
	RolloutID             int64                  `json:"rollout_id"`
	Position              int                    `json:"position"`
	Name                  string                 `json:"name"`
	Tag                   string                 `json:"tag" db:",default"`
	Devices               db.JSON[[]string]      `json:"devices" db:"devices_json"`
	Rest                  bool                   `json:"rest" db:",default"`
	Checks                db.JSON[[]string]      `json:"checks" db:"checks_json"`
	SoakSeconds           int                    `json:"soak_seconds" db:",default"`
	MinDevices            int                    `json:"min_devices" db:",default"`
	MaxFailures           int                    `json:"max_failures" db:",default"`
	InstallTimeoutSeconds int                    `json:"install_timeout_seconds" db:",default"`
	Status                string                 `json:"status" db:",default"`
	MemberIDs             db.JSON[[]int64]       `json:"member_ids" db:"member_ids_json"`
	Results               db.JSON[[]CheckResult] `json:"results" db:"results_json"`
	StartedAt             *time.Time             `json:"started_at"`
	SoakStartedAt         *time.Time             `json:"soak_started_at"`
	FinishedAt            *time.Time             `json:"finished_at"`
	ContinuedBy           string                 `json:"continued_by" db:",default"`
	Note                  string                 `json:"note" db:",default"`
	CreatedAt             time.Time              `json:"created_at"`
	UpdatedAt             time.Time              `json:"updated_at"`

	Members []WaveMember `json:"members,omitempty" db:"-"`
}

func (RolloutWave) TableName() string {
	return "rollout_waves"
}

// CheckResult is the latest outcome of one of a wave's checks.
type CheckResult struct {
	Check  string `json:"check"`
	Status string `json:"status"` // pending, passed, failed
	Detail string `json:"detail,omitempty"`
	Device string `json:"device,omitempty"`
}

// WaveMember is one device in a wave and where its update stands.
type WaveMember struct {
	DeviceID        int64      `json:"device_id"`
	Name            string     `json:"name"`
	Online          bool       `json:"online"`
	FirmwareVersion string     `json:"firmware_version"`
	DeploymentID    int64      `json:"deployment_id,omitempty"`
	Status          string     `json:"status"`
	Error           string     `json:"error,omitempty"`
	UpdatedAt       *time.Time `json:"updated_at,omitempty"`
}
