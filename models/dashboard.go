package models

import (
	"time"

	"go.laravel.com/db"
)

// Dashboard is a team's json-render spec: a flat map of elements, each a
// component from the console's dashboard catalog. Publishing gives it a slug
// served at /d/{slug} to anyone; Interactive lets those visitors use its
// controls. Version counts saves, so concurrent editors detect conflicts.
type Dashboard struct {
	ID          int64                   `json:"id"`
	TeamID      int64                   `json:"team_id"`
	Name        string                  `json:"name"`
	Spec        db.JSON[map[string]any] `json:"spec" db:"spec_json"`
	Version     int                     `json:"version"`
	Slug        *string                 `json:"slug"`
	Public      bool                    `json:"public" db:",default"`
	Interactive bool                    `json:"interactive" db:",default"`
	CreatedAt   time.Time               `json:"created_at"`
	UpdatedAt   time.Time               `json:"updated_at"`
}

// VariableSample is one recorded value of a numeric or on/off variable, kept
// so dashboards can chart a variable over the last week.
type VariableSample struct {
	ID        int64     `json:"id"`
	DeviceID  int64     `json:"device_id"`
	Key       string    `json:"key"`
	Value     float64   `json:"value"`
	SampledAt time.Time `json:"sampled_at"`
}

func (VariableSample) TableName() string {
	return "variable_samples"
}
