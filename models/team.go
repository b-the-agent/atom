package models

import "time"

const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
)

type Team struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type TeamMember struct {
	ID        int64     `json:"id"`
	TeamID    int64     `json:"team_id"`
	UserID    int64     `json:"user_id"`
	Role      string    `json:"role" db:",default"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	Team *Team `json:"team,omitzero" model:"belongs_to"`
	User *User `json:"user,omitzero" model:"belongs_to"`
}

func (TeamMember) TableName() string {
	return "team_members"
}

func (m TeamMember) CanManageTeam() bool {
	return m.Role == RoleOwner || m.Role == RoleAdmin
}

type TeamInvitation struct {
	ID        int64     `json:"id"`
	TeamID    int64     `json:"team_id"`
	Role      string    `json:"role" db:",default"`
	TokenHash string    `json:"-"`
	InvitedBy *int64    `json:"invited_by"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	Team *Team `json:"team,omitzero" model:"belongs_to"`
}

func (TeamInvitation) TableName() string {
	return "team_invitations"
}

func IsAssignableRole(role string) bool {
	return role == RoleAdmin || role == RoleMember
}
