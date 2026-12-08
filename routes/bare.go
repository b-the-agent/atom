package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/mcp"
	"app/middleware"
)

// Bare registers routes outside the web and API stacks: the MCP endpoint,
// which agents reach with a bearer token at the site's root.
func Bare(route *routing.Router, cfg *config.Config) {
	route.Middleware(mcp.RequireBearer{}, middleware.Authenticate{}).JSON().Post("/mcp", mcp.Store)
}
