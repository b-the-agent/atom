package fleetota

import (
	"net/http"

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
		dep, dispatched, err := actions.CreateOTADeployment(r, dev, release, form.Force, nil)
		if err != nil {
			return web.Fail(err)
		}
		deployments = append(deployments, dep)
		if dispatched {
			dispatchedCount++
		}
	}

	return web.Created(map[string]any{
		"deployments":      deployments,
		"dispatched_count": dispatchedCount,
	})
}
