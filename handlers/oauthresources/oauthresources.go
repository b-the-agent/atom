// Package oauthresources describes the MCP endpoint as an OAuth protected
// resource (RFC 9728), naming Atom as the server that issues its tokens.
package oauthresources

import "go.laravel.com/web"

func Show(r *web.Request) *web.Response {
	root := r.Root()

	return web.JSON(map[string]any{
		"resource":                 root + "/mcp",
		"resource_name":            "Atom",
		"authorization_servers":    []string{root},
		"bearer_methods_supported": []string{"header"},
	})
}
