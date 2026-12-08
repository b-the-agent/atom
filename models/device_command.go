package models

import "time"

const (
	CommandStatusSent        = "sent"
	CommandStatusDeferred    = "deferred"
	CommandStatusDone        = "done"
	CommandStatusFailed      = "failed"
	CommandStatusUnsupported = "unsupported"
)

// DeviceCommand is one device.command sent to a device and what the device
// answered with device.command.result.
type DeviceCommand struct {
	ID           int64      `json:"id"`
	TeamID       int64      `json:"team_id"`
	DeviceID     int64      `json:"device_id"`
	UID          string     `json:"command_id"`
	Command      string     `json:"command"`
	Status       string     `json:"status" db:",default"`
	ErrorMessage string     `json:"error" db:",default"`
	CompletedAt  *time.Time `json:"completed_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

func (DeviceCommand) TableName() string {
	return "device_commands"
}

func IsValidCommandResult(status string) bool {
	switch status {
	case CommandStatusDeferred, CommandStatusDone, CommandStatusFailed, CommandStatusUnsupported:
		return true
	default:
		return false
	}
}
