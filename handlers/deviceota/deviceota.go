package deviceota

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type StoreDeployment struct {
	ReleaseID int64 `json:"release_id"`
	Force     bool  `json:"force"`
}

func (f *StoreDeployment) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ReleaseID, rule.Required, rule.Min(1)),
	)
}

func Index(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	items, err := middleware.Scoped[models.OTADeployment](r).
		WhereEq("device_id", device.ID).
		OrderByDesc("id").
		Limit(50).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	if err := actions.HydrateDeployments(r, items); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"deployments": items})
}

func Store(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[StoreDeployment]()
	if err != nil {
		return web.Fail(err)
	}

	release, err := middleware.Scoped[models.FirmwareRelease](r).Find(r, form.ReleaseID)
	if err != nil {
		return web.Fail(err)
	}
	if device.LockedReleaseID != nil && *device.LockedReleaseID != release.ID {
		return web.Invalid("release_id", "This device is locked to another release. Unlock it or lock it to this one instead.")
	}

	dep, dispatched, err := actions.CreateOTADeployment(r, device, release, form.Force, nil)
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{
		"deployment": dep,
		"dispatched": dispatched,
	})
}
