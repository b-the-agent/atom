// Package oauthservers describes Atom as an OAuth authorization server
// (RFC 8414), so MCP clients find where to register and sign in.
package oauthservers

import (
	"go.laravel.com/web"

	"app/models"
)

func permissionNames() []string {
	names := make([]string, len(models.Permissions))
	for i, p := range models.Permissions {
		names[i] = p.Name
	}

	return names
}

func Show(r *web.Request) *web.Response {
	root := r.Root()

	return web.JSON(map[string]any{
		"issuer":                                root,
		"authorization_endpoint":                root + "/oauth/authorize",
		"token_endpoint":                        root + "/oauth/token",
		"registration_endpoint":                 root + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"scopes_supported":                      permissionNames(),
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
	})
}
