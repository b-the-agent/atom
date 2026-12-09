package publisheddashboardstate

import (
	"go.laravel.com/web"

	"app/actions"
)

// Index is what a public dashboard's page polls: the devices it shows, with
// only the components and variables its spec reaches, and the latest publish
// of each event it shows.
func Index(r *web.Request) *web.Response {
	published, err := actions.LoadPublishedDashboard(r, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}

	events, err := published.PublicEvents(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"devices": published.PublicDevices(), "events": events})
}
