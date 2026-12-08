package models

import (
	"time"

	"go.laravel.com/db"
)

// DeviceLog, DeviceSpan, and DeviceReading are what a device's firmware SDK
// reports in its telemetry frames, kept so the device page can show them.

type DeviceLog struct {
	ID       int64                   `json:"id"`
	DeviceID int64                   `json:"device_id"`
	LoggedAt time.Time               `json:"logged_at"`
	Level    string                  `json:"level"`
	Body     string                  `json:"body"`
	TraceID  string                  `json:"trace_id"`
	SpanID   string                  `json:"span_id"`
	Attrs    db.JSON[map[string]any] `json:"attrs"`
}

func (DeviceLog) TableName() string {
	return "device_logs"
}

type DeviceSpan struct {
	ID         int64                   `json:"id"`
	DeviceID   int64                   `json:"device_id"`
	TraceID    string                  `json:"trace_id"`
	SpanID     string                  `json:"span_id"`
	ParentID   string                  `json:"parent_id"`
	Name       string                  `json:"name"`
	StartedAt  time.Time               `json:"started_at"`
	DurationMs float64                 `json:"duration_ms"`
	Status     string                  `json:"status"`
	Message    string                  `json:"message"`
	Attrs      db.JSON[map[string]any] `json:"attrs"`
}

func (DeviceSpan) TableName() string {
	return "device_spans"
}

// DeviceReading is one sensor record: every field a channel reported at once,
// such as bno055's heading and pitch, or a scope() row of GPIO levels.
type DeviceReading struct {
	ID       int64                       `json:"id"`
	DeviceID int64                       `json:"device_id"`
	ReadAt   time.Time                   `json:"read_at"`
	Channel  string                      `json:"channel"`
	Fields   db.JSON[map[string]float64] `json:"fields"`
}

func (DeviceReading) TableName() string {
	return "device_readings"
}
