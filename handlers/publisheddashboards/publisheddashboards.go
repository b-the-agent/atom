// Package publisheddashboards serves public dashboards at /d/{slug} to
// anyone, signed in or not.
package publisheddashboards

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
)

func Show(r *web.Request) *web.Response {
	published, err := actions.LoadPublishedDashboard(r, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	events, err := published.PublicEvents(r)
	if err != nil {
		return web.Fail(err)
	}
	d := published.Dashboard

	return inertia.Render("DashboardPublic", inertia.Props{
		"dashboard": map[string]any{
			"name":        d.Name,
			"slug":        d.Slug,
			"spec":        d.Spec.V,
			"interactive": d.Interactive,
		},
		"devices": published.PublicDevices(),
		"events":  events,
	})
}
