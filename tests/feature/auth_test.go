package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestPeopleCanRegisterAndGetTheirOwnTeam(t *testing.T) {
	client := tests.New(t)

	client.Post("/register", url.Values{
		"name":                  {"Ada Lovelace"},
		"email":                 {"Ada@Example.com"},
		"password":              {"correct horse battery"},
		"password_confirmation": {"correct horse battery"},
	}).AssertRedirect("/").AssertAuthenticated()

	client.AssertDatabaseHas("users", db.Values{"email": "ada@example.com"})
	client.AssertDatabaseHas("teams", db.Values{"name": "Ada Lovelace's Team"})
	client.AssertDatabaseHas("team_members", db.Values{"role": models.RoleOwner})

	client.Get("/").AssertOK().
		AssertInertia("Dashboard").
		AssertProp("auth.team.name", "Ada Lovelace's Team").
		AssertProp("auth.role", models.RoleOwner)
}

func TestRegistrationValidatesItsInput(t *testing.T) {
	client := tests.New(t)
	taken := client.Create(factories.User)

	client.Post("/register", url.Values{
		"name":                  {"Imposter"},
		"email":                 {taken.Email},
		"password":              {"short"},
		"password_confirmation": {"different"},
	}).AssertInvalid("email", "password").AssertGuest()

	client.AssertDatabaseCount("teams", 0)
}

func TestUsersCanLogInAndOut(t *testing.T) {
	client := tests.New(t)
	_, owner := newTeam(t, client.Context())

	client.Post("/login", url.Values{"email": {owner.Email}, "password": {"wrong"}}).
		AssertInvalid("email").
		AssertGuest()

	client.Post("/login", url.Values{"email": {owner.Email}, "password": {"password"}}).
		AssertRedirect("/").
		AssertAuthenticatedAs(&owner)

	client.Get("/").AssertOK()
	client.GetJSON("/api/v1/devices").AssertOK()

	client.Post("/logout", nil).AssertRedirect("/login").AssertGuest()

	client.Get("/").AssertRedirect("/login")
	client.GetJSON("/api/v1/devices").AssertUnauthorized()
}

func TestGuestsReturnToThePageTheyAskedFor(t *testing.T) {
	client := tests.New(t)
	_, owner := newTeam(t, client.Context())

	client.Get("/settings").AssertRedirect("/login")

	client.Post("/login", url.Values{"email": {owner.Email}, "password": {"password"}}).
		AssertRedirect("/settings")
}

func TestRepeatedFailedLoginsAreThrottled(t *testing.T) {
	client := tests.New(t)
	_, owner := newTeam(t, client.Context())

	for range 5 {
		client.Post("/login", url.Values{"email": {owner.Email}, "password": {"wrong"}})
	}

	client.Post("/login", url.Values{"email": {owner.Email}, "password": {"password"}}).
		AssertInvalidMessage("email", "Too many login attempts").
		AssertGuest()
}
