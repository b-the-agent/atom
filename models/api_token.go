package models

import "time"

const (
	TokenScopeAdmin  = "admin"
	TokenScopeFleet  = "fleet"
	TokenScopeDevice = "device"
	// TokenScopeProvision lets devices register themselves into one fleet.
	TokenScopeProvision = "provision"
)

type APIToken struct {
	ID        int64  `json:"id"`
	TeamID    int64  `json:"team_id"`
	Name      string `json:"name"`
	TokenHash string `json:"-"`
	Scope     string `json:"scope" db:",default"`
	DeviceID  *int64 `json:"device_id"`
	// FleetID confines a fleet token to one fleet, like a Particle product token.
	FleetID    *int64     `json:"fleet_id"`
	CreatedBy  *int64     `json:"-"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`

	Device *Device `json:"device,omitzero" model:"belongs_to"`
	Fleet  *Fleet  `json:"fleet,omitzero" model:"belongs_to"`
}

func (APIToken) TableName() string {
	return "api_tokens"
}
