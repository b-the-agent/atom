package models

import (
	"encoding/json"
	"time"
)

type Device struct {
	ID              int64          `json:"id"`
	UID             string         `json:"uid"`
	Name            string         `json:"name"`
	Fleet           string         `json:"fleet" db:",default"`
	Platform        string         `json:"platform" db:",default"`
	FirmwareVersion string         `json:"firmware_version" db:",default"`
	Online          bool           `json:"online" db:",default"`
	LastSeenAt      *time.Time     `json:"last_seen_at"`
	FunctionsJSON   string         `json:"-" db:"functions_json,default"`
	MetadataJSON    string         `json:"-" db:"metadata_json,default"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`

	Functions []string       `json:"functions" db:"-"`
	Variables map[string]any `json:"variables" db:"-"`
	Metadata  map[string]any `json:"metadata" db:"-"`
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

	if variables != nil {
		d.Variables = variables
	} else {
		d.Variables = make(map[string]any)
	}
}
