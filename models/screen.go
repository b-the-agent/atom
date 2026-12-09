package models

import (
	"encoding/json"
	"time"

	"go.laravel.com/db"
)

// DeviceScreen is one display of a device and the spec it shows: what the
// firmware reported in ui.hello, changed since by Atom and agents. Revision
// counts Atom's changes; DeviceRevision is the last one the device applied.
// A pinned spec is pushed again whenever the device reconnects, so it
// survives reboots; otherwise the firmware's own spec wins after a restart.
type DeviceScreen struct {
	ID             int64                    `json:"id"`
	TeamID         int64                    `json:"team_id"`
	DeviceID       int64                    `json:"device_id"`
	Display        string                   `json:"display"`
	Info           db.JSON[ScreenInfo]      `json:"info" db:"info_json"`
	Spec           db.JSON[json.RawMessage] `json:"spec" db:"spec_json"`
	LocalSpec      db.JSON[json.RawMessage] `json:"-" db:"local_spec_json"`
	Revision       int                      `json:"revision"`
	DeviceRevision int                      `json:"device_revision"`
	Pinned         bool                     `json:"pinned"`
	Error          string                   `json:"error"`
	CreatedAt      time.Time                `json:"created_at"`
	UpdatedAt      time.Time                `json:"updated_at"`
}

// ScreenInfo is the panel as the device describes it.
type ScreenInfo struct {
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Depth  int    `json:"depth"`
	Touch  bool   `json:"touch"`
	Keys   bool   `json:"keys"`
	Kind   string `json:"kind"`
}

// UIView is a named part of a screen that firmware loads into a slot
// element, so the layout of that part lives in Atom.
type UIView struct {
	ID          int64                    `json:"id"`
	TeamID      int64                    `json:"team_id"`
	Name        string                   `json:"name"`
	Description string                   `json:"description"`
	Spec        db.JSON[json.RawMessage] `json:"spec" db:"spec_json"`
	CreatedAt   time.Time                `json:"created_at"`
	UpdatedAt   time.Time                `json:"updated_at"`
}

func (UIView) TableName() string {
	return "ui_views"
}

// UIAsset is an image screens show by name; devices get it resized and
// converted to their panel's pixel format.
type UIAsset struct {
	ID          int64     `json:"id"`
	TeamID      int64     `json:"team_id"`
	Name        string    `json:"name"`
	ContentType string    `json:"content_type"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	SizeBytes   int       `json:"size_bytes"`
	Data        []byte    `json:"-"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (UIAsset) TableName() string {
	return "ui_assets"
}
