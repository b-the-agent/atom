package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	laravelmiddleware "go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/currentteam"
	"app/handlers/dashboard"
	"app/handlers/registrations"
	"app/handlers/sessions"
	"app/handlers/settings"
	"app/handlers/teams"
	"app/middleware"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(guest *routing.Router) {
		guest.Get("/login", sessions.Create).Name("login")
		guest.Post("/login", sessions.Store)
		guest.Get("/register", registrations.Create).Name("register")
		guest.Post("/register", registrations.Store).
			Middleware(laravelmiddleware.ThrottlePerMinute(10).WithBucket("register"))
	})

	route.Middleware(auth.Authenticate{}).Group(func(user *routing.Router) {
		user.Post("/logout", sessions.Destroy).Name("logout")
		user.Post("/teams", teams.Store).Name("teams.store")
		user.Put("/current-team", currentteam.Update).Name("current-team.update")

		user.Middleware(middleware.ResolveTeam{}).Group(func(team *routing.Router) {
			team.Get("/", dashboard.Index).Name("dashboard")
			team.Get("/devices/{device}", dashboard.Show).Name("devices.show")
			team.Get("/settings", settings.Show).Name("settings")
		})
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
