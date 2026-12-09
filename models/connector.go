package models

import (
	"time"

	"go.laravel.com/crypt"
)

const (
	ConnectorAuthBearer = "bearer"
	ConnectorAuthHeader = "header"
	ConnectorAuthQuery  = "query"
	ConnectorAuthBasic  = "basic"
	ConnectorAuthNone   = "none"
)

// Connector is an outside service a team stores a credential for, such as
// Firecrawl or an AI gateway. Devices and apps never see the credential: the
// cloud calls the service for them, as a named ConnectorOperation or through
// the proxy, and adds it on the way out.
type Connector struct {
	ID      int64  `json:"id"`
	TeamID  int64  `json:"team_id"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	// AuthType says where the secret goes: an Authorization bearer token, a
	// header or query parameter named AuthName, basic auth ("user:password"),
	// or nowhere.
	AuthType   string                   `json:"auth_type" db:",default"`
	AuthName   string                   `json:"auth_name" db:",default"`
	Secret     *crypt.Encrypted[string] `json:"-"`
	SecretHint string                   `json:"secret_hint" db:",default"`
	CreatedAt  time.Time                `json:"created_at"`
	UpdatedAt  time.Time                `json:"updated_at"`
}

func (Connector) TableName() string {
	return "connectors"
}

// ConnectorOperation is one call a team saves on a connector, so a device
// asks for it by name with a few arguments and gets back only ResultPath of
// the answer, cut to MaxBytes. Path, the Query values, and Body hold
// {{argument}} placeholders.
type ConnectorOperation struct {
	ID          int64     `json:"id"`
	TeamID      int64     `json:"team_id"`
	ConnectorID int64     `json:"connector_id"`
	Name        string    `json:"name"`
	Description string    `json:"description" db:",default"`
	Method      string    `json:"method" db:",default"`
	Path        string    `json:"path"`
	QueryJSON   string    `json:"-" db:"query_json,default"`
	Body        string    `json:"body" db:",default"`
	ResultPath  string    `json:"result_path" db:",default"`
	MaxBytes    int       `json:"max_bytes" db:",default"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	Query     map[string]string `json:"query" db:"-"`
	Connector *Connector        `json:"connector,omitzero" model:"belongs_to"`
}

func (ConnectorOperation) TableName() string {
	return "connector_operations"
}

func (o *ConnectorOperation) Hydrate() {
	o.Query = decodeObject[string](o.QueryJSON)
}

// ConnectorGrant lets callers use a connector: every operation on it, or only
// OperationID. It names at most one subject: a fleet, a device tag, a device,
// or an API token such as an app's OAuth token. A grant with no subject
// covers every device in the team. AllowProxy also opens the raw proxy.
type ConnectorGrant struct {
	ID          int64   `json:"id"`
	TeamID      int64   `json:"team_id"`
	ConnectorID int64   `json:"connector_id"`
	OperationID *int64  `json:"operation_id"`
	Fleet       *string `json:"fleet"`
	Tag         *string `json:"tag"`
	DeviceID    *int64  `json:"device_id"`
	APITokenID  *int64  `json:"api_token_id" db:"api_token_id"`
	AllowProxy  bool    `json:"allow_proxy" db:",default"`
	// PerMinute caps calls in any minute (0 means the default); PerMonth caps
	// calls in a calendar month (0 means no cap).
	PerMinute int       `json:"per_minute" db:",default"`
	PerMonth  int       `json:"per_month" db:",default"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (ConnectorGrant) TableName() string {
	return "connector_grants"
}

// ConnectorRequest records one call through a connector, kept for 35 days.
type ConnectorRequest struct {
	ID          int64     `json:"id"`
	TeamID      int64     `json:"team_id"`
	ConnectorID int64     `json:"connector_id"`
	OperationID *int64    `json:"operation_id"`
	GrantID     *int64    `json:"grant_id"`
	DeviceID    *int64    `json:"device_id"`
	Caller      string    `json:"caller" db:",default"`
	Method      string    `json:"method"`
	Path        string    `json:"path"`
	Status      int       `json:"status" db:",default"`
	Error       string    `json:"error" db:",default"`
	DurationMS  int64     `json:"duration_ms" db:"duration_ms,default"`
	BytesIn     int       `json:"bytes_in" db:",default"`
	BytesOut    int       `json:"bytes_out" db:",default"`
	CreatedAt   time.Time `json:"created_at"`
}

func (ConnectorRequest) TableName() string {
	return "connector_requests"
}
