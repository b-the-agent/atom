package models

import (
	"encoding/json"
	"time"
)

type DeviceVital struct {
	ID          int64     `json:"id"`
	TeamID      int64     `json:"team_id"`
	DeviceID    int64     `json:"device_id"`
	PayloadJSON string    `json:"-"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	Payload json.RawMessage `json:"payload" db:"-"`
}

func (DeviceVital) TableName() string {
	return "device_vitals"
}
