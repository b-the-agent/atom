package dashboardpages

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

// Index renders the team's dashboards. Creating and editing them goes
// through the JSON API.
func Index(r *web.Request) *web.Response {
	dashboards, err := middleware.Scoped[models.Dashboard](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Dashboards", inertia.Props{
		"dashboards": dashboards,
		"canManage":  middleware.CallerFrom(r).Can(middleware.Manage),
	})
}

// Show renders one dashboard with every team device, since its editor can
// add any of them.
func Show(r *web.Request) *web.Response {
	dashboard, err := middleware.Scoped[models.Dashboard](r).FromRoute(r, "dashboard")
	if err != nil {
		return web.Fail(err)
	}
	devices, err := middleware.Scoped[models.Device](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.HydrateDevices(r, devices); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("DashboardShow", inertia.Props{
		"dashboard": dashboard,
		"devices":   devices,
		"canManage": middleware.CallerFrom(r).Can(middleware.Manage),
	})
}
