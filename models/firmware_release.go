package models

import "time"

type FirmwareRelease struct {
	ID          int64     `json:"id"`
	TeamID      int64     `json:"team_id"`
	UID         string    `json:"uid"`
	Version     string    `json:"version"`
	Platform    string    `json:"platform" db:",default"`
	Fleet       string    `json:"fleet" db:",default"`
	Filename    string    `json:"filename"`
	StoragePath string    `json:"-" db:"storage_path"`
	SHA256      string    `json:"sha256"`
	SizeBytes   int64     `json:"size_bytes"`
	Notes       string    `json:"notes" db:",default"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (FirmwareRelease) TableName() string {
	return "firmware_releases"
}
