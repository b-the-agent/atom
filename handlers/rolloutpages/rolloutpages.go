// Package rolloutpages renders the console's rollout list and rollout pages.
package rolloutpages

import (
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

func Index(r *web.Request) *web.Response {
	rows, err := middleware.Scoped[models.Rollout](r).OrderByDesc("id").Limit(50).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	rollouts := make([]models.Rollout, 0, len(rows))
	for _, row := range rows {
		full, err := actions.LoadRollout(r, row.ID)
		if err != nil {
			return web.Fail(err)
		}
		rollouts = append(rollouts, full)
	}

	releases, err := middleware.Scoped[models.FirmwareRelease](r).OrderByDesc("id").Get(r)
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

	fleets := []string{}
	for _, d := range devices {
		if d.Fleet != "" && !slices.Contains(fleets, d.Fleet) {
			fleets = append(fleets, d.Fleet)
		}
	}
	slices.Sort(fleets)

	return inertia.Render("Rollouts", inertia.Props{
		"rollouts": rollouts,
		"releases": releases,
		"devices":  devices,
		"fleets":   fleets,
	})
}

func Show(r *web.Request) *web.Response {
	row, err := middleware.Scoped[models.Rollout](r).FromRoute(r, "rollout")
	if err != nil {
		return web.Fail(err)
	}
	rollout, err := actions.LoadRollout(r, row.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("RolloutShow", inertia.Props{"rollout": rollout})
}
