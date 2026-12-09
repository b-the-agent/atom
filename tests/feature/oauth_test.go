package feature_test

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

const callback = "http://localhost:33418/callback"

type oauthClientResp struct {
	ClientID string `json:"client_id"`
}

type oauthTokenResp struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	Error       string `json:"error"`
}

func pkce(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func authorizeQuery(clientID, verifier string) url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {callback},
		"state":                 {"xyz"},
		"code_challenge":        {pkce(verifier)},
		"code_challenge_method": {"S256"},
	}
}

// approve submits the consent form and returns where Atom sent the browser.
func approve(t *testing.T, browser *laraveltest.Client, query url.Values, allow bool) *url.URL {
	t.Helper()

	form := url.Values{}
	for k, v := range query {
		form[k] = v
	}
	form.Set("approve", map[bool]string{true: "1", false: "0"}[allow])

	res := browser.Post("/oauth/authorize", form).AssertStatus(http.StatusFound)
	location, err := url.Parse(res.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(location.String(), callback+"?") {
		t.Fatalf("expected a redirect to the client's callback, got %q", res.Header.Get("Location"))
	}
	if location.Query().Get("state") != "xyz" {
		t.Fatalf("expected the state to come back, got %q", location)
	}

	return location
}

func redeem(client *laraveltest.Client, clientID, code, verifier string) oauthTokenResp {
	return client.Post("/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"code":          {code},
		"redirect_uri":  {callback},
		"code_verifier": {verifier},
	}).JSON[oauthTokenResp]()
}

func TestAnMCPClientSignsInWithOAuth(t *testing.T) {
	client := tests.New(t)
	team, _ := newTeam(t, client.Context())
	member := newMember(t, client.Context(), team, models.RoleMember)

	challenge := client.PostJSON("/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"}).
		AssertUnauthorized().Header.Get("WWW-Authenticate")
	if !strings.Contains(challenge, `resource_metadata="`) || !strings.Contains(challenge, "/.well-known/oauth-protected-resource/mcp") {
		t.Fatalf("expected the challenge to point at the resource metadata, got %q", challenge)
	}
	resource := client.GetJSON("/.well-known/oauth-protected-resource/mcp").AssertOK().JSON[map[string]any]()
	if !strings.HasSuffix(resource["resource"].(string), "/mcp") {
		t.Fatalf("expected the MCP endpoint as the resource, got %v", resource)
	}
	server := client.GetJSON("/.well-known/oauth-authorization-server").AssertOK().JSON[map[string]any]()
	if !strings.HasSuffix(server["registration_endpoint"].(string), "/oauth/register") {
		t.Fatalf("expected a registration endpoint, got %v", server)
	}

	client.PostJSON("/oauth/register", map[string]any{"client_name": "Evil", "redirect_uris": []string{"http://evil.example/cb"}}).
		AssertStatus(http.StatusBadRequest)
	registered := client.PostJSON("/oauth/register", map[string]any{"client_name": "Claude Code", "redirect_uris": []string{callback}}).
		AssertCreated().JSON[oauthClientResp]()

	verifier := strings.Repeat("v", 50)
	query := authorizeQuery(registered.ClientID, verifier)
	path := "/oauth/authorize?" + query.Encode()

	client.NewBrowser().Get(path).AssertRedirect("/login")

	browser := logIn(client, member)
	browser.Get(path).AssertOK().AssertInertia("auth/AuthorizeApp").AssertProp("client.name", "Claude Code")

	elsewhere := authorizeQuery(registered.ClientID, verifier)
	elsewhere.Set("redirect_uri", "http://localhost:9999/elsewhere")
	browser.Get("/oauth/authorize?" + elsewhere.Encode()).AssertStatus(http.StatusBadRequest)
	otherPort := authorizeQuery(registered.ClientID, verifier)
	otherPort.Set("redirect_uri", "http://localhost:9999/callback")
	browser.Get("/oauth/authorize?" + otherPort.Encode()).AssertOK()
	implicit := authorizeQuery(registered.ClientID, verifier)
	implicit.Set("response_type", "token")
	browser.Get("/oauth/authorize?" + implicit.Encode()).AssertStatus(http.StatusBadRequest)

	denied := approve(t, browser, query, false)
	if denied.Query().Get("error") != "access_denied" || denied.Query().Get("code") != "" {
		t.Fatalf("expected a refusal without a code, got %q", denied)
	}

	code := approve(t, browser, query, true).Query().Get("code")
	if code == "" {
		t.Fatal("expected an authorization code")
	}
	granted := redeem(client, registered.ClientID, code, verifier)
	if granted.TokenType != "Bearer" || granted.AccessToken == "" {
		t.Fatalf("expected a bearer token, got %+v", granted)
	}
	if replay := redeem(client, registered.ClientID, code, verifier); replay.Error != "invalid_grant" {
		t.Fatalf("a code must work once, got %+v", replay)
	}

	tools := client.WithToken(granted.AccessToken).
		PostJSON("/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).
		AssertOK().JSON[mcpResponse]().Result.Tools
	if len(tools) == 0 {
		t.Fatal("expected the signed-in client to list tools")
	}
	client.AssertDatabaseHas("api_tokens", map[string]any{"name": "Claude Code", "scope": models.TokenScopeFleet, "created_by": member.ID})

	stolen := approve(t, browser, query, true).Query().Get("code")
	if guess := redeem(client, registered.ClientID, stolen, strings.Repeat("w", 50)); guess.Error != "invalid_grant" {
		t.Fatalf("a wrong verifier must fail, got %+v", guess)
	}
	if retry := redeem(client, registered.ClientID, stolen, verifier); retry.Error != "invalid_grant" {
		t.Fatalf("a wrong verifier must spend the code, got %+v", retry)
	}
}

type appTokenResp struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
}

func TestAnAppGetsOnlyThePermissionsAndFleetItWasGranted(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, owner := newTeam(t, ctx)
	admin := newToken(t, ctx, team, models.TokenScopeAdmin)
	api := client.WithToken(admin)
	api.PostJSON("/api/v1/devices", map[string]any{"name": "porch", "fleet": "home"}).AssertCreated()
	api.PostJSON("/api/v1/devices", map[string]any{"name": "lathe", "fleet": "shop"}).AssertCreated()

	registered := client.PostJSON("/oauth/register", map[string]any{"client_name": "Home Assistant", "redirect_uris": []string{callback}}).
		AssertCreated().JSON[oauthClientResp]()
	verifier := strings.Repeat("h", 50)
	query := authorizeQuery(registered.ClientID, verifier)
	browser := logIn(client, owner)

	bogus := authorizeQuery(registered.ClientID, verifier)
	bogus.Set("scope", "devices:read root:everything")
	browser.Get("/oauth/authorize?" + bogus.Encode()).AssertStatus(http.StatusBadRequest)

	query.Set("scope", "devices:control devices:read")
	browser.Get("/oauth/authorize?"+query.Encode()).AssertOK().
		AssertProp("permissions.0.name", "devices:read").
		AssertProp("permissions.1.name", "devices:control").
		AssertProp("fleets.0", "home")

	query.Set("fleet", "home")
	code := approve(t, browser, query, true).Query().Get("code")
	granted := client.Post("/oauth/token", url.Values{
		"grant_type": {"authorization_code"}, "client_id": {registered.ClientID}, "code": {code},
		"redirect_uri": {callback}, "code_verifier": {verifier},
	}).JSON[appTokenResp]()
	if granted.AccessToken == "" || granted.RefreshToken == "" || granted.ExpiresIn != 3600 || granted.Scope != "devices:read devices:control" {
		t.Fatalf("expected an expiring token with a refresh token and its scope, got %+v", granted)
	}

	app := client.WithToken(granted.AccessToken)
	devices := app.GetJSON("/api/v1/devices").AssertOK().JSON[map[string][]map[string]any]()["devices"]
	if len(devices) != 1 || devices[0]["name"] != "porch" {
		t.Fatalf("expected the app to see only the home fleet, got %v", devices)
	}
	porch := int64(devices[0]["id"].(float64))
	app.PutJSON("/api/v1/devices/"+strconv.FormatInt(porch, 10)+"/variables/mode", map[string]any{"value": "away"}).AssertOK()
	app.PatchJSON("/api/v1/devices/"+strconv.FormatInt(porch, 10), map[string]any{"name": "renamed"}).AssertForbidden()
	app.GetJSON("/api/v1/tokens").AssertForbidden()
	app.GetJSON("/api/v1/members").AssertForbidden()
	app.PostJSON("/api/v1/operations/anything/invocations", map[string]any{}).AssertForbidden()
	listed := app.PostJSON("/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).AssertOK().JSON[mcpResponse]().Result.Tools
	names := map[string]bool{}
	for _, tool := range listed {
		names[tool.Name] = true
	}
	if !names["list_devices"] || !names["call_device_function"] || names["update_device"] || names["list_api_tokens"] {
		t.Fatalf("expected MCP to list only the tools the app's permissions reach, got %v", names)
	}

	tokenID := api.GetJSON("/api/v1/tokens").AssertOK().JSON[map[string][]map[string]any]()["tokens"][0]["id"]

	// An hour later the access token is spent; the refresh token replaces it in place.
	client.Travel(61 * time.Minute)
	app.GetJSON("/api/v1/devices").AssertUnauthorized()
	refreshed := client.Post("/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "client_id": {registered.ClientID}, "refresh_token": {granted.RefreshToken},
	}).JSON[appTokenResp]()
	if refreshed.AccessToken == "" || refreshed.AccessToken == granted.AccessToken || refreshed.RefreshToken == granted.RefreshToken {
		t.Fatalf("expected a new access and refresh token, got %+v", refreshed)
	}
	client.WithToken(refreshed.AccessToken).GetJSON("/api/v1/devices").AssertOK()
	if replay := client.Post("/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "client_id": {registered.ClientID}, "refresh_token": {granted.RefreshToken},
	}).JSON[appTokenResp](); replay.Error != "invalid_grant" {
		t.Fatalf("a refresh token must work once, got %+v", replay)
	}
	tokens := api.GetJSON("/api/v1/tokens").AssertOK().JSON[map[string][]map[string]any]()["tokens"]
	if tokens[0]["name"] != "Home Assistant" || tokens[0]["id"] != tokenID {
		t.Fatalf("expected the app to keep its token row across refreshes, got %v", tokens)
	}

	// Revoking the token ends the refresh token too.
	api.Delete("/api/v1/tokens/" + strconv.FormatInt(int64(tokenID.(float64)), 10)).AssertNoContent()
	if revoked := client.Post("/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "client_id": {registered.ClientID}, "refresh_token": {refreshed.RefreshToken},
	}).JSON[appTokenResp](); revoked.Error != "invalid_grant" {
		t.Fatalf("a revoked app must not refresh, got %+v", revoked)
	}
}

func TestAnAppCannotReachPastTheFleetOrPermissionsItWasGranted(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, owner := newTeam(t, ctx)
	client.WithToken(newToken(t, ctx, team, models.TokenScopeAdmin)).
		PostJSON("/api/v1/devices", map[string]any{"name": "porch", "fleet": "home"}).AssertCreated()
	registered := client.PostJSON("/oauth/register", map[string]any{"client_name": "Home Assistant", "redirect_uris": []string{callback}}).
		AssertCreated().JSON[oauthClientResp]()
	browser := logIn(client, owner)

	signIn := func(scope, fleet string) *laraveltest.Client {
		verifier := strings.Repeat("v", 50)
		query := authorizeQuery(registered.ClientID, verifier)
		if scope != "" {
			query.Set("scope", scope)
		}
		if fleet != "" {
			query.Set("fleet", fleet)
		}
		code := approve(t, browser, query, true).Query().Get("code")
		granted := client.Post("/oauth/token", url.Values{
			"grant_type": {"authorization_code"}, "client_id": {registered.ClientID}, "code": {code},
			"redirect_uri": {callback}, "code_verifier": {verifier},
		}).JSON[appTokenResp]()
		return client.WithToken(granted.AccessToken)
	}

	// The owner confined it to one fleet, so it reaches no team-wide admin route.
	fleetBound := signIn("", "home")
	fleetBound.GetJSON("/api/v1/devices").AssertOK()
	fleetBound.PostJSON("/api/v1/tokens", map[string]any{"name": "escape"}).AssertForbidden()
	fleetBound.PostJSON("/api/v1/connectors", map[string]any{"name": "x", "base_url": "https://example.com", "auth_type": "none"}).AssertForbidden()

	// Managing dashboards doesn't open devices to the public through one.
	dashboardsOnly := signIn("dashboards:manage", "")
	dashboardsOnly.PostJSON("/api/v1/dashboards", map[string]any{"name": "private"}).AssertCreated()
	dashboardsOnly.PostJSON("/api/v1/dashboards", map[string]any{"name": "open", "slug": "open", "public": true, "interactive": true}).AssertForbidden()

	// Not even team:manage lets an app mint a token without its limits.
	signIn("team:manage", "").PostJSON("/api/v1/tokens", map[string]any{"name": "escape"}).AssertForbidden()
}
