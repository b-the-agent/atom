// Package fleetfirmware releases firmware to a fleet: every device in it that
// isn't a development device is updated to the release and kept on it.
package fleetfirmware

import (
	"errors"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/fleets"
	"app/middleware"
	"app/models"
)

type UpdateFleetFirmware struct {
	ReleaseID int64 `json:"release_id"`
}

func (f *UpdateFleetFirmware) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ReleaseID, rule.Required, rule.Min(1)),
	)
}

func Update(r *web.Request) *web.Response {
	fleet, err := fleets.Find(r)
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateFleetFirmware]()
	if err != nil {
		return web.Fail(err)
	}

	release, err := middleware.Scoped[models.FirmwareRelease](r).Find(r, form.ReleaseID)
	if err != nil {
		return web.Fail(err)
	}

	deployments, err := actions.ReleaseFleetFirmware(r, &fleet, release)
	if errors.Is(err, actions.ErrFleetRolloutGoing) || errors.Is(err, actions.ErrFleetPlatform) {
		var invalid validation.Errors
		invalid.Add("release_id", err.Error())

		return web.InvalidErrors(invalid)
	}
	if err != nil {
		return web.Fail(err)
	}

	updated, err := fleets.Find(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"fleet": updated, "deployments": deployments})
}

func Destroy(r *web.Request) *web.Response {
	fleet, err := fleets.Find(r)
	if err != nil {
		return web.Fail(err)
	}

	if err := actions.UnreleaseFleetFirmware(r, &fleet); err != nil {
		return web.Fail(err)
	}

	updated, err := fleets.Find(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"fleet": updated})
}
