package fleetota

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type StoreFleetDeployment struct {
	ReleaseID  int64 `json:"release_id"`
	OnlineOnly bool  `json:"online_only"`
	Force      bool  `json:"force"`
}

func (f *StoreFleetDeployment) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ReleaseID, rule.Required, rule.Min(1)),
	)
}

func Store(r *web.Request) *web.Response {
	fleet := r.PathValue("fleet")
	if fleet == "" {
		return web.Abort(http.StatusBadRequest)
	}

	form, err := r.Validate[StoreFleetDeployment]()
	if err != nil {
		return web.Fail(err)
	}

	release, err := middleware.Scoped[models.FirmwareRelease](r).Find(r, form.ReleaseID)
	if err != nil {
		return web.Fail(err)
	}

	q := middleware.Scoped[models.Device](r).WhereEq("fleet", fleet)
	if form.OnlineOnly {
		q = q.WhereEq("online", true)
	}

	devices, err := q.OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	deployments := make([]models.OTADeployment, 0, len(devices))
	dispatchedCount := 0
	for _, dev := range devices {
		if dev.LockedReleaseID != nil || !dev.Approved() {
			continue
		}
		dep, dispatched, err := actions.CreateOTADeployment(r, dev, release, form.Force, nil)
		if err != nil {
			return web.Fail(err)
		}
		deployments = append(deployments, dep)
		if dispatched {
			dispatchedCount++
		}
	}

	// Deploying to a whole fleet that has released firmware releases this build,
	// so its devices aren't put back on the old one when they reconnect...
	released, err := middleware.Scoped[models.Fleet](r).WhereEq("name", fleet).WhereNotNull("firmware_release_id").First(r)
	if err == nil {
		if err := model.Update(r, &released, db.Values{"firmware_release_id": &release.ID}); err != nil {
			return web.Fail(err)
		}
	} else if !db.IsNotFound(err) {
		return web.Fail(err)
	}

	return web.Created(map[string]any{
		"deployments":      deployments,
		"dispatched_count": dispatchedCount,
	})
}
