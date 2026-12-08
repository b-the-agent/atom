package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/actions"
	"app/database/factories"
	"app/models"
	"app/tests"
)

func logIn(client *laraveltest.Client, user models.User) *laraveltest.Client {
	browser := client.NewBrowser()
	browser.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertRedirect("/")

	return browser
}

func TestAnInvitationLinkAdmitsOnePerson(t *testing.T) {
	client := tests.New(t)
	team, owner := newTeam(t, client.Context())
	_, guest := newTeam(t, client.Context())
	_, latecomer := newTeam(t, client.Context())

	link := logIn(client, owner).From("/settings").
		Post("/settings/invitations", url.Values{"role": {models.RoleAdmin}}).
		AssertOK().
		Flash[string]("invitationLink")
	if !strings.Contains(link, "/invitations/inv_") {
		t.Fatalf("expected an invitation link, got %q", link)
	}
	path := link[strings.Index(link, "/invitations/"):]

	client.NewBrowser().Get(path).AssertRedirect("/login")

	asGuest := logIn(client, guest)
	asGuest.Get(path).AssertOK().AssertInertia("auth/AcceptInvitation").AssertProp("team.name", team.Name)
	asGuest.Post(path, nil).AssertRedirect("/")
	asGuest.Get("/").AssertProp("auth.team.id", team.ID).AssertProp("auth.role", models.RoleAdmin)

	logIn(client, latecomer).Post(path, nil).AssertNotFound()
	client.AssertDatabaseCount("team_invitations", 0)
	client.AssertDatabaseMissing("team_members", db.Values{"team_id": team.ID, "user_id": latecomer.ID})
}

func TestInvitationsExpire(t *testing.T) {
	client := tests.New(t)
	team, owner := newTeam(t, client.Context())
	_, guest := newTeam(t, client.Context())

	_, token, err := actions.CreateInvitation(client.Context(), team.ID, &owner.ID, models.RoleMember)
	if err != nil {
		t.Fatal(err)
	}

	client.Travel(8 * 24 * time.Hour)

	client.ActingAs(&guest).Post("/invitations/"+token, nil).AssertNotFound()
	client.AssertDatabaseMissing("team_members", db.Values{"team_id": team.ID, "user_id": guest.ID})
}

func TestOnlyManagersChangeTheTeam(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, owner := newTeam(t, ctx)
	member := newMember(t, ctx, team, models.RoleMember)
	other, _ := newTeam(t, ctx)
	outsider := newMember(t, ctx, other, models.RoleMember)

	membership := func(user models.User, in models.Team) models.TeamMember {
		m, err := actions.FindMembership(ctx, user.ID, in.ID)
		if err != nil {
			t.Fatal(err)
		}

		return m
	}
	memberPath := fmt.Sprintf("/settings/members/%d", membership(member, team).ID)
	ownerPath := fmt.Sprintf("/settings/members/%d", membership(owner, team).ID)
	outsiderPath := fmt.Sprintf("/settings/members/%d", membership(outsider, other).ID)

	asMember := client.ActingAs(&member)
	asMember.Get("/settings").AssertOK().AssertProp("canManage", false).AssertPropMissing("tokens")
	asMember.Post("/settings/invitations", url.Values{"role": {models.RoleMember}}).AssertForbidden()
	asMember.Patch("/settings/team", url.Values{"name": {"Mine now"}}).AssertForbidden()
	asMember.Patch(memberPath, url.Values{"role": {models.RoleAdmin}}).AssertForbidden()
	asMember.Delete(ownerPath).AssertForbidden()

	asOwner := client.ActingAs(&owner)
	asOwner.Get("/settings").AssertOK().AssertProp("canManage", true).AssertProp("members.1.user.email", member.Email)
	asOwner.Post("/settings/invitations", url.Values{"role": {models.RoleOwner}}).AssertInvalid("role")
	asOwner.Patch(outsiderPath, url.Values{"role": {models.RoleAdmin}}).AssertNotFound()
	asOwner.Delete(outsiderPath).AssertNotFound()
	asOwner.Patch("/settings/team", url.Values{"name": {"Renamed"}})
	client.AssertDatabaseHas("teams", db.Values{"id": team.ID, "name": "Renamed"})

	asOwner.Patch(memberPath, url.Values{"role": {models.RoleAdmin}})
	client.AssertDatabaseHas("team_members", db.Values{"user_id": member.ID, "role": models.RoleAdmin})

	// An admin manages members but never the owner.
	asMember.Patch(ownerPath, url.Values{"role": {models.RoleMember}}).AssertForbidden()
	asMember.Delete(ownerPath).AssertForbidden()
	client.AssertDatabaseHas("team_members", db.Values{"user_id": owner.ID, "role": models.RoleOwner})
}

func TestARemovedMemberLosesTheTeam(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, owner := newTeam(t, ctx)
	own, member := newTeam(t, ctx)
	if err := actions.AddTeamMember(ctx, team.ID, member.ID, models.RoleMember); err != nil {
		t.Fatal(err)
	}
	if err := actions.SwitchTeam(ctx, &member, team.ID); err != nil {
		t.Fatal(err)
	}
	membership, err := actions.FindMembership(ctx, member.ID, team.ID)
	if err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&member).Get("/").AssertProp("auth.team.id", team.ID)

	client.ActingAs(&owner).Delete(fmt.Sprintf("/settings/members/%d", membership.ID))

	client.ActingAs(&member).Get("/").AssertOK().AssertProp("auth.team.id", own.ID)
	client.ActingAs(&member).WithHeader("X-Team-ID", fmt.Sprint(team.ID)).GetJSON("/api/v1/devices").AssertConflict()
}

func TestUsersSwitchBetweenTheirTeams(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	first, owner := newTeam(t, ctx)
	foreign, _ := newTeam(t, ctx)

	asOwner := logIn(client, owner)
	asOwner.Post("/teams", url.Values{"name": {"Workshop"}}).AssertRedirect("/")
	asOwner.Get("/").AssertProp("auth.team.name", "Workshop").AssertProp("auth.role", models.RoleOwner)

	asOwner.Put("/current-team", url.Values{"team_id": {fmt.Sprint(first.ID)}}).AssertRedirect("/")
	asOwner.Get("/").AssertProp("auth.team.id", first.ID)

	asOwner.Put("/current-team", url.Values{"team_id": {fmt.Sprint(foreign.ID)}}).AssertNotFound()
	asOwner.Get("/").AssertProp("auth.team.id", first.ID)
}

func TestAnOperatorClaimsATeamFromTheConsole(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	user := client.Create(factories.User)

	legacy := models.Team{Name: "Default", Slug: "default"}
	if err := model.Create(ctx, &legacy); err != nil {
		t.Fatal(err)
	}

	client.Command("team:add-member default nobody@example.com").AssertFailed()
	client.Command("team:add-member default " + user.Email).AssertSuccessful()

	client.AssertDatabaseHas("team_members", db.Values{"team_id": legacy.ID, "user_id": user.ID, "role": models.RoleOwner})
	client.ActingAs(&user).Get("/").AssertOK().AssertProp("auth.team.slug", "default")
}

func TestLosingAManagerRoleRevokesWhatItHandedOut(t *testing.T) {
	strip := map[string]func(owner *laraveltest.Client, path string){
		"removed": func(owner *laraveltest.Client, path string) { owner.Delete(path) },
		"demoted": func(owner *laraveltest.Client, path string) {
			owner.Patch(path, url.Values{"role": {models.RoleMember}})
		},
	}

	for name, strip := range strip {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t)
			ctx := client.Context()
			team, owner := newTeam(t, ctx)
			admin := newMember(t, ctx, team, models.RoleAdmin)
			membership, err := actions.FindMembership(ctx, admin.ID, team.ID)
			if err != nil {
				t.Fatal(err)
			}

			asAdmin := logIn(client, admin)
			own := asAdmin.PostJSON("/api/v1/tokens", map[string]any{"name": "mine"}).
				AssertCreated().JSON[tokenCreateResp]().Plaintext
			chained := client.WithToken(own).PostJSON("/api/v1/tokens", map[string]any{"name": "minted with mine"}).
				AssertCreated().JSON[tokenCreateResp]().Plaintext
			link := asAdmin.From("/settings").
				Post("/settings/invitations", url.Values{"role": {models.RoleAdmin}}).
				Flash[string]("invitationLink")
			ownersToken := logIn(client, owner).PostJSON("/api/v1/tokens", map[string]any{"name": "owner's"}).
				AssertCreated().JSON[tokenCreateResp]().Plaintext

			strip(logIn(client, owner), fmt.Sprintf("/settings/members/%d", membership.ID))

			client.WithToken(own).GetJSON("/api/v1/devices").AssertStatus(http.StatusUnauthorized)
			client.WithToken(chained).GetJSON("/api/v1/devices").AssertStatus(http.StatusUnauthorized)
			logIn(client, admin).Post(link[strings.Index(link, "/invitations/"):], nil).AssertNotFound()
			client.WithToken(ownersToken).GetJSON("/api/v1/devices").AssertOK()
		})
	}
}

func TestAdminTokensManageTheTeamOverTheAPI(t *testing.T) {
	client := tests.New(t)
	team, owner := newTeam(t, client.Context())
	other, _ := newTeam(t, client.Context())
	admin := newMember(t, client.Context(), team, models.RoleAdmin)
	_, adminsToken, err := actions.CreateToken(client.Context(), team.ID, "admin's", models.TokenScopeAdmin, nil, &admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	ownerToken := client.WithToken(newToken(t, client.Context(), team, models.TokenScopeAdmin))
	fleetToken := client.WithToken(newToken(t, client.Context(), team, models.TokenScopeFleet))

	fleetToken.PatchJSON("/api/v1/team", map[string]any{"name": "Nope"}).AssertForbidden()
	ownerToken.PatchJSON("/api/v1/team", map[string]any{"name": "Greenhouse"}).AssertOK().AssertJSONPath("team.name", "Greenhouse")
	fleetToken.GetJSON("/api/v1/team").AssertOK().AssertJSONPath("team.name", "Greenhouse")

	type memberList struct {
		Members []models.TeamMember `json:"members"`
	}
	members := fleetToken.GetJSON("/api/v1/members").AssertOK().JSON[memberList]().Members
	byUser := map[int64]models.TeamMember{}
	for _, m := range members {
		byUser[m.UserID] = m
	}
	if len(members) != 2 || byUser[owner.ID].User == nil || byUser[owner.ID].User.Email != owner.Email {
		t.Fatalf("expected the owner and the admin with their emails, got %+v", members)
	}

	ownerToken.PatchJSON(fmt.Sprintf("/api/v1/members/%d", byUser[owner.ID].ID), map[string]any{"role": models.RoleMember}).AssertForbidden()
	ownerToken.PatchJSON(fmt.Sprintf("/api/v1/members/%d", byUser[admin.ID].ID), map[string]any{"role": models.RoleMember}).
		AssertOK().AssertJSONPath("member.role", models.RoleMember)
	client.WithToken(adminsToken).GetJSON("/api/v1/team").AssertUnauthorized()

	created := ownerToken.PostJSON("/api/v1/invitations", map[string]any{"role": models.RoleAdmin}).AssertCreated()
	if link := created.JSON[map[string]any]()["link"].(string); !strings.Contains(link, "/invitations/inv_") {
		t.Fatalf("expected an invitation link, got %q", link)
	}
	type invitationList struct {
		Invitations []models.TeamInvitation `json:"invitations"`
	}
	invitations := ownerToken.GetJSON("/api/v1/invitations").AssertOK().JSON[invitationList]().Invitations
	if len(invitations) != 1 || invitations[0].Role != models.RoleAdmin {
		t.Fatalf("expected one admin invitation, got %+v", invitations)
	}
	client.WithToken(newToken(t, client.Context(), other, models.TokenScopeAdmin)).
		DeleteJSON(fmt.Sprintf("/api/v1/invitations/%d", invitations[0].ID)).AssertNotFound()
	ownerToken.DeleteJSON(fmt.Sprintf("/api/v1/invitations/%d", invitations[0].ID)).AssertNoContent()

	ownerToken.DeleteJSON(fmt.Sprintf("/api/v1/members/%d", byUser[admin.ID].ID)).AssertNoContent()
	client.AssertDatabaseMissing("team_members", db.Values{"team_id": team.ID, "user_id": admin.ID})
}
