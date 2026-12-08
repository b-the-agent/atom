package fleetpages

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/fleets"
	"app/middleware"
	"app/models"
)

type otherDevice struct {
	ID    int64  `json:"id"`
	UID   string `json:"uid"`
	Name  string `json:"name"`
	Fleet string `json:"fleet"`
}

// Index renders the Fleets console page.
func Index(r *web.Request) *web.Response {
	fleets, err := actions.LoadFleets(r, middleware.CallerFrom(r).Team.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Fleets", inertia.Props{"fleets": fleets})
}

// Show renders one fleet with its devices, releases, and recent deployments.
func Show(r *web.Request) *web.Response {
	fleet, err := fleets.Find(r)
	if err != nil {
		return web.Fail(err)
	}

	all, err := middleware.Scoped[models.Device](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	devices := make([]models.Device, 0)
	others := make([]otherDevice, 0)
	deviceIDs := make([]int64, 0)
	for _, d := range all {
		if d.Fleet == fleet.Name {
			devices = append(devices, d)
			deviceIDs = append(deviceIDs, d.ID)
		} else {
			others = append(others, otherDevice{ID: d.ID, UID: d.UID, Name: d.Name, Fleet: d.Fleet})
		}
	}
	if err := actions.HydrateDevices(r, devices); err != nil {
		return web.Fail(err)
	}

	releases, err := middleware.Scoped[models.FirmwareRelease](r).
		WhereGroup(func(q *model.Builder[models.FirmwareRelease]) *model.Builder[models.FirmwareRelease] {
			q = q.WhereEq("fleet", fleet.Name)
			if fleet.FirmwareReleaseID != nil {
				q = q.OrWhereEq("id", *fleet.FirmwareReleaseID)
			}
			return q
		}).
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	var rollout *models.Rollout
	active, err := middleware.Scoped[models.Rollout](r).
		WhereEq("fleet", fleet.Name).
		WhereIn("status", []string{models.RolloutStatusRunning, models.RolloutStatusWaiting, models.RolloutStatusHalted}).
		OrderByDesc("id").
		First(r)
	if err == nil {
		rollout = &active
	} else if !db.IsNotFound(err) {
		return web.Fail(err)
	}

	deployments := make([]models.OTADeployment, 0)
	if len(deviceIDs) > 0 {
		deployments, err = middleware.Scoped[models.OTADeployment](r).WhereIn("device_id", deviceIDs).OrderByDesc("id").Limit(50).Get(r)
		if err != nil {
			return web.Fail(err)
		}
	}
	if err := actions.HydrateDeployments(r, deployments); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("FleetShow", inertia.Props{
		"fleet":        fleet,
		"devices":      devices,
		"otherDevices": others,
		"releases":     releases,
		"deployments":  deployments,
		"rollout":      rollout,
	})
}
