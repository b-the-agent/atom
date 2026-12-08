package actions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/str"

	"app/models"
)

const invitationLifetime = 7 * 24 * time.Hour

var (
	ErrNoTeam            = errors.New("user does not belong to a team")
	ErrInvitationInvalid = errors.New("invitation is invalid or has expired")
)

func CreateTeam(ctx context.Context, owner *models.User, name string) (models.Team, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (models.Team, error) {
		slug, err := uniqueTeamSlug(ctx, name)
		if err != nil {
			return models.Team{}, err
		}

		team := models.Team{Name: name, Slug: slug}
		if err := model.Create(ctx, &team); err != nil {
			return models.Team{}, fmt.Errorf("create team: %w", err)
		}

		if err := AddTeamMember(ctx, team.ID, owner.ID, models.RoleOwner); err != nil {
			return models.Team{}, err
		}

		return team, SwitchTeam(ctx, owner, team.ID)
	})
}

func AddTeamMember(ctx context.Context, teamID, userID int64, role string) error {
	member := models.TeamMember{TeamID: teamID, UserID: userID, Role: role}
	if err := model.Create(ctx, &member); err != nil {
		return fmt.Errorf("add team member: %w", err)
	}

	return nil
}

// CurrentMembership returns the user's membership of the team they work in,
// falling back to their oldest team when that one is gone.
func CurrentMembership(ctx context.Context, user *models.User) (models.TeamMember, error) {
	if user.CurrentTeamID != nil {
		member, err := FindMembership(ctx, user.ID, *user.CurrentTeamID)
		if err == nil || !db.IsNotFound(err) {
			return member, err
		}
	}

	member, err := model.Query[models.TeamMember]().
		With("team").
		WhereEq("user_id", user.ID).
		OrderBy("id").
		First(ctx)
	if db.IsNotFound(err) {
		return models.TeamMember{}, ErrNoTeam
	}
	if err != nil {
		return models.TeamMember{}, fmt.Errorf("find team membership: %w", err)
	}

	return member, SwitchTeam(ctx, user, member.TeamID)
}

func Memberships(ctx context.Context, userID int64) ([]models.TeamMember, error) {
	return model.Query[models.TeamMember]().
		With("team").
		WhereEq("user_id", userID).
		OrderBy("id").
		Get(ctx)
}

func FindMembership(ctx context.Context, userID, teamID int64) (models.TeamMember, error) {
	return model.Query[models.TeamMember]().
		With("team").
		WhereEq("user_id", userID).
		WhereEq("team_id", teamID).
		First(ctx)
}

func SwitchTeam(ctx context.Context, user *models.User, teamID int64) error {
	if err := model.Update(ctx, user, db.Values{"current_team_id": teamID}); err != nil {
		return fmt.Errorf("switch team: %w", err)
	}

	return nil
}

// RevokeGrants deletes what a member handed out, so losing a role also ends
// the API tokens and invitation links they could use to get it back.
func RevokeGrants(ctx context.Context, teamID, userID int64) error {
	_, err := model.Query[models.APIToken]().
		WhereEq("team_id", teamID).
		WhereEq("created_by", userID).
		WhereNe("scope", models.TokenScopeDevice).
		Delete(ctx)
	if err != nil {
		return fmt.Errorf("revoke tokens: %w", err)
	}

	_, err = model.Query[models.TeamInvitation]().
		WhereEq("team_id", teamID).
		WhereEq("invited_by", userID).
		Delete(ctx)
	if err != nil {
		return fmt.Errorf("revoke invitations: %w", err)
	}

	return nil
}

// CreateInvitation records invitedBy so the link dies with that member's access.
func CreateInvitation(ctx context.Context, teamID int64, invitedBy *int64, role string) (models.TeamInvitation, string, error) {
	plaintext, hash, err := generateSecret("inv_")
	if err != nil {
		return models.TeamInvitation{}, "", err
	}

	invitation := models.TeamInvitation{
		TeamID:    teamID,
		Role:      role,
		TokenHash: hash,
		InvitedBy: invitedBy,
		ExpiresAt: date.Now(ctx).Add(invitationLifetime),
	}
	if err := model.Create(ctx, &invitation); err != nil {
		return models.TeamInvitation{}, "", fmt.Errorf("create invitation: %w", err)
	}

	return invitation, plaintext, nil
}

func FindInvitation(ctx context.Context, plaintext string) (models.TeamInvitation, error) {
	invitation, err := model.Query[models.TeamInvitation]().
		With("team").
		WhereEq("token_hash", HashToken(plaintext)).
		Where("expires_at", ">", date.Now(ctx)).
		First(ctx)
	if db.IsNotFound(err) {
		return models.TeamInvitation{}, ErrInvitationInvalid
	}

	return invitation, err
}

// AcceptInvitation spends the invitation, so each link admits one person.
func AcceptInvitation(ctx context.Context, user *models.User, plaintext string) (models.Team, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (models.Team, error) {
		invitation, err := FindInvitation(ctx, plaintext)
		if err != nil {
			return models.Team{}, err
		}

		_, err = FindMembership(ctx, user.ID, invitation.TeamID)
		if db.IsNotFound(err) {
			err = AddTeamMember(ctx, invitation.TeamID, user.ID, invitation.Role)
		}
		if err != nil {
			return models.Team{}, err
		}

		if err := model.Delete(ctx, &invitation); err != nil {
			return models.Team{}, fmt.Errorf("spend invitation: %w", err)
		}

		return *invitation.Team, SwitchTeam(ctx, user, invitation.TeamID)
	})
}

func uniqueTeamSlug(ctx context.Context, name string) (string, error) {
	base := str.Slug(name)
	if base == "" {
		base = "team"
	}

	for slug := base; ; slug = base + "-" + strings.ToLower(str.Random(4)) {
		taken, err := model.Query[models.Team]().WhereEq("slug", slug).Exists(ctx)
		if err != nil {
			return "", fmt.Errorf("check team slug: %w", err)
		}
		if !taken {
			return slug, nil
		}
	}
}
