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
	TagsJSON        string     `json:"-" db:"tags_json,default"`
	InfoUpdatedAt   *time.Time `json:"info_updated_at"`
	// Reported by the device in device.hello and device.goodbye.
	VariableTypesJSON    string     `json:"-" db:"variable_types_json,default"`
	LastResetReason      string     `json:"last_reset_reason" db:",default"`
	SafeMode             bool       `json:"safe_mode" db:",default"`
	LastDisconnectReason string     `json:"last_disconnect_reason" db:",default"`
	SleepingUntil        *time.Time `json:"sleeping_until"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`

	Functions     []string          `json:"functions" db:"-"`
	Variables     map[string]any    `json:"variables" db:"-"`
	VariableTypes map[string]string `json:"variable_types" db:"-"`
	Metadata      map[string]any    `json:"metadata" db:"-"`
	Info          map[string]any    `json:"info" db:"-"`
	Tags          []string          `json:"tags" db:"-"`
}

func (d *Device) DecodeTags() []string {
	tags := make([]string, 0)
	if d.TagsJSON != "" {
		_ = json.Unmarshal([]byte(d.TagsJSON), &tags)
	}
	return tags
}

// DecodeInfo returns what the device last reported about itself: chip and
// network facts from its hello frame, and its latest "sys" telemetry sample.
func (d *Device) DecodeInfo() map[string]any {
	return decodeObject[any](d.InfoJSON)
}

func (d *Device) Hydrate(variables map[string]any) {
	fns := make([]string, 0)
	if d.FunctionsJSON != "" {
		_ = json.Unmarshal([]byte(d.FunctionsJSON), &fns)
	}
	d.Functions = fns

	d.Metadata = decodeObject[any](d.MetadataJSON)
	d.Info = d.DecodeInfo()
	d.VariableTypes = decodeObject[string](d.VariableTypesJSON)
	d.Tags = d.DecodeTags()

	if variables != nil {
		d.Variables = variables
	} else {
		d.Variables = make(map[string]any)
	}
}

func decodeObject[V any](raw string) map[string]V {
	out := make(map[string]V)
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}

	return out
}
