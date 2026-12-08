package feature_test

import (
	"context"
	"testing"

	"app/actions"
	"app/database/factories"
	"app/models"
)

// newTeam creates a team with a new user as its owner, as registering does.
func newTeam(t testing.TB, ctx context.Context) (models.Team, models.User) {
	t.Helper()

	owner, err := factories.User.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	team, err := actions.CreateTeam(ctx, &owner, owner.Name+"'s Team")
	if err != nil {
		t.Fatal(err)
	}

	return team, owner
}

func newMember(t testing.TB, ctx context.Context, team models.Team, role string) models.User {
	t.Helper()

	user, err := factories.User.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := actions.AddTeamMember(ctx, team.ID, user.ID, role); err != nil {
		t.Fatal(err)
	}
	if err := actions.SwitchTeam(ctx, &user, team.ID); err != nil {
		t.Fatal(err)
	}

	return user
}

func newToken(t testing.TB, ctx context.Context, team models.Team, scope string) string {
	t.Helper()

	_, plaintext, err := actions.CreateToken(ctx, team.ID, scope+"-token", scope, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	return plaintext
}
