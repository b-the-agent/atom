package models

import "time"

type DeviceEvent struct {
	ID             int64     `json:"id"`
	TeamID         int64     `json:"team_id"`
	Name           string    `json:"name"`
	Data           string    `json:"data"`
	ContentType    string    `json:"content_type" db:",default"`
	SourceDeviceID *int64    `json:"source_device_id"`
	SourceName     string    `json:"source_name"`
	Fleet          string    `json:"fleet" db:",default"`
	TTLSeconds     int       `json:"ttl_seconds" db:",default"`
	Private        bool      `json:"private" db:",default"`
	PublishedAt    time.Time `json:"published_at"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (DeviceEvent) TableName() string {
	return "device_events"
}
