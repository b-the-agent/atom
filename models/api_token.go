package models

import (
	"encoding/json"
	"slices"
	"time"
)

const (
	TokenScopeAdmin  = "admin"
	TokenScopeFleet  = "fleet"
	TokenScopeDevice = "device"
	// TokenScopeProvision lets devices register themselves into one fleet.
	TokenScopeProvision = "provision"
)

// Permissions an app asks for when it signs in with OAuth. A token that
// carries any reaches only the routes they name, on top of its role; a token
// without them (devices, the CLI, tokens made in settings) reaches whatever
// its role does.
const (
	PermissionDevicesRead      = "devices:read"
	PermissionDevicesControl   = "devices:control"
	PermissionDevicesManage    = "devices:manage"
	PermissionFirmwareManage   = "firmware:manage"
	PermissionDashboardsManage = "dashboards:manage"
	PermissionConnectorsInvoke = "connectors:invoke"
	PermissionTeamManage       = "team:manage"
)

type Permission struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Permissions lists every permission with what it lets an app do, in the
// order the consent page shows them.
var Permissions = []Permission{
	{PermissionDevicesRead, "See devices, their variables, components, events, fleets, and firmware"},
	{PermissionDevicesControl, "Set variables, call functions, send commands, and publish events"},
	{PermissionDevicesManage, "Add, rename, move, approve, and delete devices and fleets"},
	{PermissionFirmwareManage, "Upload firmware and start updates and rollouts"},
	{PermissionDashboardsManage, "Create, edit, publish, and delete dashboards"},
	{PermissionConnectorsInvoke, "Call the team's connectors that a grant opens to it"},
	{PermissionTeamManage, "Manage members, API tokens, connectors, and ledgers"},
}

func KnownPermission(name string) bool {
	return slices.ContainsFunc(Permissions, func(p Permission) bool { return p.Name == name })
}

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
	// PermissionsJSON narrows an app's OAuth token; empty means its role's full reach.
	PermissionsJSON string `json:"-" db:"permissions_json,default"`
	// ExpiresAt ends an OAuth access token; the app refreshes it in place,
	// so the token keeps its ID and the grants that name it.
	ExpiresAt        *time.Time `json:"expires_at"`
	OAuthClientID    *int64     `json:"oauth_client_id" db:"oauth_client_id"`
	RefreshTokenHash *string    `json:"-"`
	RefreshExpiresAt *time.Time `json:"refresh_expires_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`

	Permissions []string `json:"permissions" db:"-"`

	Device *Device `json:"device,omitzero" model:"belongs_to"`
	Fleet  *Fleet  `json:"fleet,omitzero" model:"belongs_to"`
}

func (APIToken) TableName() string {
	return "api_tokens"
}

func (t *APIToken) Hydrate() {
	t.Permissions = nil
	if t.PermissionsJSON != "" {
		if err := json.Unmarshal([]byte(t.PermissionsJSON), &t.Permissions); err != nil {
			// Unreadable permissions still narrow the token, to nothing.
			t.Permissions = []string{"invalid"}
		}
	}
}

// Expired reports whether an OAuth access token has run out.
func (t *APIToken) Expired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}
