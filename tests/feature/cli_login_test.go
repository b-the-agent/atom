package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

type cliLoginResp struct {
	Code                    string `json:"code"`
	Secret                  string `json:"secret"`
	VerificationURIComplete string `json:"verification_uri_complete"`
}

type cliTokenResp struct {
	Token string      `json:"token"`
	Team  models.Team `json:"team"`
}

func startCLILogin(t *testing.T, client *laraveltest.Client) cliLoginResp {
	t.Helper()

	return client.PostJSON("/api/v1/cli-logins", map[string]any{"name": "raygen-mac"}).
		AssertCreated().
		JSON[cliLoginResp]()
}

func TestAMemberSignsInTheCLIFromTheBrowser(t *testing.T) {
	client := tests.New(t)
	_, _ = newTeam(t, client.Context())
	team, _ := newTeam(t, client.Context())
	member := newMember(t, client.Context(), team, models.RoleMember)

	login := startCLILogin(t, client)
	poll := map[string]any{"secret": login.Secret}
	client.PostJSON("/api/v1/cli-login-tokens", poll).AssertStatus(http.StatusAccepted)

	path := "/cli/login?code=" + login.Code
	if !strings.HasPrefix(login.VerificationURIComplete, "http") || !strings.HasSuffix(login.VerificationURIComplete, path) {
		t.Fatalf("expected an absolute link to %s, got %q", path, login.VerificationURIComplete)
	}
	client.NewBrowser().Get(path).AssertRedirect("/login")

	asMember := logIn(client, member)
	asMember.Get(path).AssertOK().AssertInertia("auth/AuthorizeCli").AssertProp("login.name", "raygen-mac")
	asMember.Post("/cli/login", url.Values{"code": {login.Code}}).AssertRedirect("/")

	// Once approved, the code can't be redirected to someone else's team.
	_, stranger := newTeam(t, client.Context())
	logIn(client, stranger).From(path).Post("/cli/login", url.Values{"code": {login.Code}}).AssertRedirect(path)

	redeemed := client.PostJSON("/api/v1/cli-login-tokens", poll).AssertCreated().JSON[cliTokenResp]()
	if redeemed.Team.ID != team.ID {
		t.Fatalf("expected a token for team %d, got team %d", team.ID, redeemed.Team.ID)
	}
	client.AssertDatabaseHas("api_tokens", db.Values{
		"team_id": team.ID, "created_by": member.ID, "scope": models.TokenScopeFleet, "name": "CLI on raygen-mac",
	})

	// A member's CLI reaches as far as the member does.
	asCLI := client.WithToken(redeemed.Token)
	asCLI.GetJSON("/api/v1/devices").AssertOK()
	asCLI.GetJSON("/api/v1/tokens").AssertForbidden()

	// Each sign-in hands out one token.
	client.PostJSON("/api/v1/cli-login-tokens", poll).AssertStatus(http.StatusGone)
	client.AssertDatabaseCount("cli_logins", 0)
}

func TestAnOwnersCLIManagesTheTeam(t *testing.T) {
	client := tests.New(t)
	_, owner := newTeam(t, client.Context())

	login := startCLILogin(t, client)
	logIn(client, owner).Post("/cli/login", url.Values{"code": {login.Code}}).AssertRedirect("/")

	token := client.PostJSON("/api/v1/cli-login-tokens", map[string]any{"secret": login.Secret}).
		AssertCreated().
		JSON[cliTokenResp]().Token
	client.WithToken(token).GetJSON("/api/v1/tokens").AssertOK()
}

func TestCLISignInCodesExpire(t *testing.T) {
	client := tests.New(t)
	_, owner := newTeam(t, client.Context())

	login := startCLILogin(t, client)
	client.Travel(11 * time.Minute)

	logIn(client, owner).From("/cli/login").
		Post("/cli/login", url.Values{"code": {login.Code}}).
		AssertRedirect("/cli/login")
	client.PostJSON("/api/v1/cli-login-tokens", map[string]any{"secret": login.Secret}).AssertStatus(http.StatusGone)
	client.AssertDatabaseCount("api_tokens", 0)
}
