package models

import (
	"encoding/json"
	"time"
)

type DeviceVariable struct {
	ID        int64     `json:"id"`
	DeviceID  int64     `json:"device_id"`
	Key       string    `json:"key"`
	ValueJSON string    `json:"value_json"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (DeviceVariable) TableName() string {
	return "device_variables"
}

func (v DeviceVariable) DecodeValue() any {
	var val any
	if err := json.Unmarshal([]byte(v.ValueJSON), &val); err != nil {
		return v.ValueJSON
	}

	return val
}
