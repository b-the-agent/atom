package feature_test

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"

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
	client.AssertDatabaseHas("api_tokens", map[string]any{"name": "Claude Code (MCP)", "scope": models.TokenScopeFleet, "created_by": member.ID})

	stolen := approve(t, browser, query, true).Query().Get("code")
	if guess := redeem(client, registered.ClientID, stolen, strings.Repeat("w", 50)); guess.Error != "invalid_grant" {
		t.Fatalf("a wrong verifier must fail, got %+v", guess)
	}
	if retry := redeem(client, registered.ClientID, stolen, verifier); retry.Error != "invalid_grant" {
		t.Fatalf("a wrong verifier must spend the code, got %+v", retry)
	}
}
