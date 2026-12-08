package models

import (
	"encoding/json"
	"time"
)

const (
	LedgerScopeDevice = "device"
	LedgerScopeFleet  = "fleet"
	LedgerScopeTeam   = "team"

	LedgerCloudToDevice = "cloud_to_device"
	LedgerDeviceToCloud = "device_to_cloud"
)

// Ledger is a cloud-synced JSON document, one instance per device, fleet, or
// team depending on its scope, like Particle's Ledger.
type Ledger struct {
	ID          int64     `json:"id"`
	TeamID      int64     `json:"team_id"`
	Name        string    `json:"name"`
	Description string    `json:"description" db:",default"`
	Scope       string    `json:"scope"`
	Direction   string    `json:"direction"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type LedgerInstance struct {
	ID         int64     `json:"id"`
	TeamID     int64     `json:"team_id"`
	LedgerID   int64     `json:"ledger_id"`
	ScopeValue string    `json:"scope"`
	DataJSON   string    `json:"-"`
	UpdatedBy  string    `json:"updated_by" db:",default"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`

	Data json.RawMessage `json:"data" db:"-"`
}

func (i *LedgerInstance) Hydrate() {
	i.Data = json.RawMessage(i.DataJSON)
}
