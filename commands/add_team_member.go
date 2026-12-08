package commands

import (
	"context"
	"flag"
	"fmt"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
)

// AddTeamMember adds a registered user to a team, such as the first owner of
// the Default team that holds devices from before logins existed.
type AddTeamMember struct {
	role string
}

func (*AddTeamMember) Name() string        { return "team:add-member" }
func (*AddTeamMember) Description() string { return "Add a registered user to a team" }

func (a *AddTeamMember) Flags(flags *flag.FlagSet) {
	flags.StringVar(&a.role, "role", models.RoleOwner, "The member's `role`: owner, admin, or member")
}

func (*AddTeamMember) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "team", Description: "The team's slug", Required: true},
		{Name: "email", Description: "The user's email address", Required: true},
	}
}

func (a *AddTeamMember) Run(ctx context.Context, c *console.Console) error {
	if a.role != models.RoleOwner && !models.IsAssignableRole(a.role) {
		return fmt.Errorf("unknown role %q", a.role)
	}

	team, err := model.Query[models.Team]().WhereEq("slug", c.Args[0]).First(ctx)
	if db.IsNotFound(err) {
		return fmt.Errorf("no team has the slug %q", c.Args[0])
	}
	if err != nil {
		return err
	}

	user, err := model.Query[models.User]().WhereEq("email", strings.ToLower(c.Args[1])).First(ctx)
	if db.IsNotFound(err) {
		return fmt.Errorf("no user has the email %q: register in the dashboard first", c.Args[1])
	}
	if err != nil {
		return err
	}

	member, err := actions.FindMembership(ctx, user.ID, team.ID)
	switch {
	case db.IsNotFound(err):
		err = actions.AddTeamMember(ctx, team.ID, user.ID, a.role)
	case err == nil:
		err = model.Update(ctx, &member, db.Values{"role": a.role})
	}
	if err != nil {
		return err
	}

	c.Successf("%s is now %s of %s.", user.Email, a.role, team.Name)

	return nil
}
