package models

import (
	"encoding/json"
	"net/url"
	"slices"
	"time"
)

// OAuthClient is an app that registered itself to sign in to Atom, such as
// an MCP client. Clients are public: they prove themselves with PKCE, not a secret.
type OAuthClient struct {
	ID               int64     `json:"-"`
	ClientID         string    `json:"client_id"`
	Name             string    `json:"client_name"`
	RedirectURIsJSON string    `json:"-" db:"redirect_uris_json"`
	CreatedAt        time.Time `json:"-"`
	UpdatedAt        time.Time `json:"-"`
}

func (OAuthClient) TableName() string {
	return "oauth_clients"
}

func (c OAuthClient) RedirectURIs() []string {
	var uris []string
	_ = json.Unmarshal([]byte(c.RedirectURIsJSON), &uris)
	return uris
}

// Redirects reports whether the client registered uri. A loopback URI may
// come back on any port, since native apps take whichever port is free (RFC 8252).
func (c OAuthClient) Redirects(uri string) bool {
	registered := c.RedirectURIs()
	if slices.Contains(registered, uri) {
		return true
	}

	asked, err := url.Parse(uri)
	if err != nil || asked.Scheme != "http" || !IsLoopback(asked) {
		return false
	}

	return slices.ContainsFunc(registered, func(raw string) bool {
		u, err := url.Parse(raw)
		return err == nil && u.Scheme == "http" && u.Hostname() == asked.Hostname() &&
			u.Path == asked.Path && u.RawQuery == asked.RawQuery
	})
}

func IsLoopback(u *url.URL) bool {
	host := u.Hostname()

	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// OAuthCode is an authorization code a member approved, which the client
// trades once for an API token.
type OAuthCode struct {
	ID            int64  `json:"id"`
	CodeHash      string `json:"-"`
	OAuthClientID int64  `json:"oauth_client_id" db:"oauth_client_id"`
	TeamID        int64  `json:"team_id"`
	UserID        int64  `json:"user_id"`
	RedirectURI   string `json:"redirect_uri" db:"redirect_uri"`
	CodeChallenge string `json:"-"`
	// PermissionsJSON and FleetID carry what the member approved to the token.
	PermissionsJSON string    `json:"-" db:"permissions_json,default"`
	FleetID         *int64    `json:"fleet_id"`
	ExpiresAt       time.Time `json:"expires_at"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (OAuthCode) TableName() string {
	return "oauth_codes"
}
