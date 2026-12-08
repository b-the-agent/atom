package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/deviceevents"
	"app/handlers/devicefunctions"
	"app/handlers/devices"
	"app/handlers/devicevariables"
	"app/handlers/eventstream"
	"app/handlers/tokens"
	"app/handlers/ws"
	"app/middleware"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)

	route.Prefix("/v1").Group(func(v1 *routing.Router) {
		v1.Post("/tokens", tokens.Store)

		admin := v1.Middleware(middleware.TokenAuth{RequireAdmin: true})
		admin.Get("/tokens", tokens.Index)
		admin.Delete("/tokens/{token}", tokens.Destroy)

		authed := v1.Middleware(middleware.TokenAuth{})
		authed.Get("/devices", devices.Index)
		authed.Post("/devices", devices.Store)
		authed.Get("/devices/{device}", devices.Show)
		authed.Patch("/devices/{device}", devices.Update)
		authed.Delete("/devices/{device}", devices.Destroy)

		authed.Get("/devices/{device}/variables", devicevariables.Index)
		authed.Put("/devices/{device}/variables/{key}", devicevariables.Update)
		authed.Post("/devices/{device}/functions/{name}", devicefunctions.Store)

		authed.Get("/events", deviceevents.Index)
		authed.Post("/events", deviceevents.Store)
		authed.Get("/events/stream", eventstream.Show)
		authed.Handle("GET /ws", ws.Handler())
	})
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
