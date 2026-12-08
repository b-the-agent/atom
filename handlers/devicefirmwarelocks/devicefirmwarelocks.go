// Package devicefirmwarelocks pins a device to one release, like locking
// firmware on a Particle product device.
package devicefirmwarelocks

import (
	"errors"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type UpdateLock struct {
	ReleaseID int64 `json:"release_id"`
}

func (f *UpdateLock) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ReleaseID, rule.Required, rule.Min(1)),
	)
}

func Update(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateLock]()
	if err != nil {
		return web.Fail(err)
	}

	release, err := middleware.Scoped[models.FirmwareRelease](r).Find(r, form.ReleaseID)
	if err != nil {
		return web.Fail(err)
	}

	dep, err := actions.LockDeviceFirmware(r, &device, &release)
	if errors.Is(err, actions.ErrDevicePlatform) {
		return web.Invalid("release_id", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}

	return respond(r, device, dep)
}

func Destroy(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	dep, err := actions.LockDeviceFirmware(r, &device, nil)
	if err != nil {
		return web.Fail(err)
	}

	return respond(r, device, dep)
}

func respond(r *web.Request, device models.Device, dep *models.OTADeployment) *web.Response {
	if err := actions.HydrateDevice(r, &device); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"device": device, "deployment": dep})
}
