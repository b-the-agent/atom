package models

import (
	"encoding/json"
	"time"
)

type Device struct {
	ID              int64      `json:"id"`
	TeamID          int64      `json:"team_id"`
	UID             string     `json:"uid"`
	Name            string     `json:"name"`
	Fleet           string     `json:"fleet" db:",default"`
	Platform        string     `json:"platform" db:",default"`
	FirmwareVersion string     `json:"firmware_version" db:",default"`
	Online          bool       `json:"online" db:",default"`
	LastSeenAt      *time.Time `json:"last_seen_at"`
	FunctionsJSON   string     `json:"-" db:"functions_json,default"`
	MetadataJSON    string     `json:"-" db:"metadata_json,default"`
	InfoJSON        string     `json:"-" db:"info_json,default"`
	InfoUpdatedAt   *time.Time `json:"info_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`

	Functions []string       `json:"functions" db:"-"`
	Variables map[string]any `json:"variables" db:"-"`
	Metadata  map[string]any `json:"metadata" db:"-"`
	Info      map[string]any `json:"info" db:"-"`
}

// DecodeInfo returns what the device last reported about itself: chip and
// network facts from its hello frame, and its latest "sys" telemetry sample.
func (d *Device) DecodeInfo() map[string]any {
	info := make(map[string]any)
	if d.InfoJSON != "" {
		_ = json.Unmarshal([]byte(d.InfoJSON), &info)
	}
	return info
}

func (d *Device) Hydrate(variables map[string]any) {
	fns := make([]string, 0)
	if d.FunctionsJSON != "" {
		_ = json.Unmarshal([]byte(d.FunctionsJSON), &fns)
	}
	d.Functions = fns

	meta := make(map[string]any)
	if d.MetadataJSON != "" {
		_ = json.Unmarshal([]byte(d.MetadataJSON), &meta)
	}
	d.Metadata = meta
	d.Info = d.DecodeInfo()

	if variables != nil {
		d.Variables = variables
	} else {
		d.Variables = make(map[string]any)
	}
}
