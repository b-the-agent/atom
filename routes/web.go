package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/dashboard"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", dashboard.Index).Name("dashboard")
	route.Get("/devices/{device}", dashboard.Show).Name("devices.show")

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
