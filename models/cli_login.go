package models

import "time"

// CLILogin is a pending `atom login`: the terminal holds the secret and polls
// with it, and a signed-in member approves the matching code in the browser.
type CLILogin struct {
	ID         int64     `json:"id"`
	Code       string    `json:"code"`
	SecretHash string    `json:"-"`
	Name       string    `json:"name"`
	TeamID     *int64    `json:"team_id"`
	UserID     *int64    `json:"user_id"`
	ExpiresAt  time.Time `json:"expires_at"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (CLILogin) TableName() string {
	return "cli_logins"
}
