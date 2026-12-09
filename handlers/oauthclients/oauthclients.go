// Package oauthclients lets MCP clients register themselves (RFC 7591).
package oauthclients

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/actions"
)

type Registration struct {
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[Registration]()
	if err != nil {
		return invalid("invalid_client_metadata", "Send client_name and redirect_uris as JSON.")
	}

	name := form.ClientName
	if name == "" {
		name = "MCP client"
	}
	if len(name) > 120 {
		return invalid("invalid_client_metadata", "client_name may be at most 120 characters.")
	}

	client, err := actions.RegisterOAuthClient(r, name, form.RedirectURIs)
	if errors.Is(err, actions.ErrOAuthRedirectInvalid) {
		return invalid("invalid_redirect_uri", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{
		"client_id":                  client.ClientID,
		"client_id_issued_at":        client.CreatedAt.Unix(),
		"client_name":                client.Name,
		"redirect_uris":              client.RedirectURIs(),
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

func invalid(code, description string) *web.Response {
	return web.JSON(map[string]string{"error": code, "error_description": description}).WithStatus(http.StatusBadRequest)
}
