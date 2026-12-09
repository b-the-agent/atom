package models

import (
	"encoding/json"
	"time"

	"go.laravel.com/crypt"
)

// Webhook types Atom sends. An endpoint with no Types gets all of them, but
// WebhookDeviceEvent only for event names that start with one of its Prefixes.
const (
	WebhookDeviceOnline        = "device.online"
	WebhookDeviceOffline       = "device.offline"
	WebhookDeviceEvent         = "device.event"
	WebhookOTAFailed           = "ota.failed"
	WebhookOTACompleted        = "ota.completed"
	WebhookRolloutStateChanged = "rollout.state_changed"
	WebhookTest                = "webhook.test"
)

var WebhookTypes = []string{
	WebhookDeviceOnline, WebhookDeviceOffline, WebhookDeviceEvent,
	WebhookOTAFailed, WebhookOTACompleted, WebhookRolloutStateChanged,
}

// Webhook is an endpoint a team's notices are posted to, signed with Secret.
// The secret goes in once and never comes back out.
type Webhook struct {
	ID            int64                   `json:"id"`
	TeamID        int64                   `json:"team_id"`
	Name          string                  `json:"name" db:",default"`
	URL           string                  `json:"url"`
	Secret        crypt.Encrypted[string] `json:"-"`
	SecretHint    string                  `json:"secret_hint" db:",default"`
	TypesJSON     string                  `json:"-" db:"types_json,default"`
	PrefixesJSON  string                  `json:"-" db:"prefixes_json,default"`
	DeviceIDsJSON string                  `json:"-" db:"device_ids_json,default"`
	FleetsJSON    string                  `json:"-" db:"fleets_json,default"`
	Enabled       bool                    `json:"enabled" db:",default"`
	CreatedAt     time.Time               `json:"created_at"`
	UpdatedAt     time.Time               `json:"updated_at"`

	Types     []string `json:"types" db:"-"`
	Prefixes  []string `json:"prefixes" db:"-"`
	DeviceIDs []int64  `json:"device_ids" db:"-"`
	Fleets    []string `json:"fleets" db:"-"`
}

func (Webhook) TableName() string {
	return "webhooks"
}

func (w *Webhook) Hydrate() {
	w.Types, w.Prefixes, w.Fleets = []string{}, []string{}, []string{}
	w.DeviceIDs = []int64{}
	_ = json.Unmarshal([]byte(w.TypesJSON), &w.Types)
	_ = json.Unmarshal([]byte(w.PrefixesJSON), &w.Prefixes)
	_ = json.Unmarshal([]byte(w.DeviceIDsJSON), &w.DeviceIDs)
	_ = json.Unmarshal([]byte(w.FleetsJSON), &w.Fleets)
}

// WebhookDelivery is one notice on its way to one endpoint. Payload is the
// exact body, so every retry sends the same event.
type WebhookDelivery struct {
	ID            int64      `json:"id"`
	TeamID        int64      `json:"team_id"`
	WebhookID     int64      `json:"webhook_id"`
	DeviceID      *int64     `json:"device_id"`
	EventID       string     `json:"event_id"`
	Type          string     `json:"type"`
	Payload       string     `json:"-"`
	Attempts      int        `json:"attempts" db:",default"`
	LastStatus    int        `json:"last_status" db:",default"`
	LastError     string     `json:"last_error" db:",default"`
	NextAttemptAt *time.Time `json:"next_attempt_at"`
	DeliveredAt   *time.Time `json:"delivered_at"`
	FailedAt      *time.Time `json:"failed_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (WebhookDelivery) TableName() string {
	return "webhook_deliveries"
}
