package models

import (
	"time"

	"go.laravel.com/db"
)

const (
	WidgetControl = "control"
	WidgetValue   = "value"
	WidgetChart   = "chart"
)

// Dashboard is a team's page of widgets, each showing or controlling one
// component of one device. Any number of devices can share a dashboard.
type Dashboard struct {
	ID        int64                      `json:"id"`
	TeamID    int64                      `json:"team_id"`
	Name      string                     `json:"name"`
	Widgets   db.JSON[[]DashboardWidget] `json:"widgets" db:"widgets_json"`
	CreatedAt time.Time                  `json:"created_at"`
	UpdatedAt time.Time                  `json:"updated_at"`
}

// DashboardWidget names a device component and, for a value or a chart, the
// state role it shows, such as a thermostat's temperature.
type DashboardWidget struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	DeviceID  int64  `json:"device_id"`
	Component string `json:"component"`
	Role      string `json:"role,omitempty"`
	Hours     int    `json:"hours,omitempty"`
	Title     string `json:"title,omitempty"`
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
