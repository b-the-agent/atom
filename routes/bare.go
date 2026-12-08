package routes

import (
	"go.laravel.com/config"
	laravelmiddleware "go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/handlers/mcp"
	"app/handlers/oauthclients"
	"app/handlers/oauthresources"
	"app/handlers/oauthservers"
	"app/handlers/oauthtokens"
	"app/middleware"
)

// Bare registers routes outside the web and API stacks: the MCP endpoint,
// which agents reach with a bearer token at the site's root, and the OAuth
// endpoints MCP clients use to get one.
func Bare(route *routing.Router, cfg *config.Config) {
	route.Middleware(mcp.RequireBearer{}, middleware.Authenticate{}).JSON().Post("/mcp", mcp.Store)

	route.Get("/.well-known/oauth-protected-resource", oauthresources.Show)
	route.Get("/.well-known/oauth-protected-resource/mcp", oauthresources.Show)
	route.Get("/.well-known/oauth-authorization-server", oauthservers.Show)

	oauth := route.JSON()
	oauth.Post("/oauth/register", oauthclients.Store).
		Middleware(laravelmiddleware.ThrottlePerMinute(10).WithBucket("oauth-register"))
	oauth.Post("/oauth/token", oauthtokens.Store).
		Middleware(laravelmiddleware.ThrottlePerMinute(30).WithBucket("oauth-token"))
}
