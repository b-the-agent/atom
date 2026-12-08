package feature_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

type tokenCreateResp struct {
	Token     models.APIToken `json:"token"`
	Plaintext string          `json:"plaintext"`
}

type tokenListResp struct {
	Tokens []models.APIToken `json:"tokens"`
}

func TestTokenBootstrapAndLifecycle(t *testing.T) {
	client := tests.New(t)

	// Bootstrap: first token creation succeeds without auth when zero tokens exist.
	created := client.PostJSON("/api/v1/tokens", map[string]any{
		"name":  "root-admin",
		"scope": "admin",
	}).AssertCreated().JSON[tokenCreateResp]()

	if !strings.HasPrefix(created.Plaintext, "dos_") {
		t.Fatalf("expected plaintext token prefix dos_, got %q", created.Plaintext)
	}
	if created.Token.Scope != "admin" {
		t.Fatalf("expected admin scope, got %q", created.Token.Scope)
	}

	// Subsequent unauthenticated token creation is rejected with 401.
	client.PostJSON("/api/v1/tokens", map[string]any{
		"name": "unauthorized",
	}).AssertStatus(http.StatusUnauthorized)

	// Admin can create a fleet-scoped token.
	fleetTok := client.WithToken(created.Plaintext).PostJSON("/api/v1/tokens", map[string]any{
		"name":  "fleet-reader",
		"scope": "fleet",
	}).AssertCreated().JSON[tokenCreateResp]()

	// Non-admin token cannot create or list tokens (403).
	client.WithToken(fleetTok.Plaintext).PostJSON("/api/v1/tokens", map[string]any{
		"name": "blocked",
	}).AssertStatus(http.StatusForbidden)
	client.WithToken(fleetTok.Plaintext).GetJSON("/api/v1/tokens").AssertStatus(http.StatusForbidden)

	// Admin can list tokens and hashes are never exposed.
	listRes := client.WithToken(created.Plaintext).GetJSON("/api/v1/tokens").AssertOK()
	if strings.Contains(listRes.Body, "token_hash") {
		t.Fatal("token list response must not expose token_hash")
	}
	list := listRes.JSON[tokenListResp]()
	if len(list.Tokens) != 2 {
		t.Fatalf("expected 2 tokens, got %d", len(list.Tokens))
	}

	// Admin can revoke the fleet token, and revoked token stops working.
	client.WithToken(created.Plaintext).
		DeleteJSON(fmt.Sprintf("/api/v1/tokens/%d", fleetTok.Token.ID)).
		AssertStatus(http.StatusNoContent)

	client.WithToken(fleetTok.Plaintext).GetJSON("/api/v1/devices").AssertStatus(http.StatusUnauthorized)
}
