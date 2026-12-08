// Package provisions lets a device register itself with its fleet's
// provisioning key, like a Particle device coming online in a product.
package provisions

import (
	"errors"
	"net/http"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type StoreProvision struct {
	HardwareID      string `json:"hardware_id"`
	Name            string `json:"name"`
	Platform        string `json:"platform"`
	FirmwareVersion string `json:"firmware_version"`
}

func (f *StoreProvision) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.HardwareID, rule.Required, rule.Max(64)),
		rule.Field(&f.Name, rule.Max(120)),
		rule.Field(&f.Platform, rule.Max(80)),
		rule.Field(&f.FirmwareVersion, rule.Max(64)),
	)
}

func Store(r *web.Request) *web.Response {
	caller := middleware.CallerFrom(r)
	if caller.Token == nil || caller.Token.Scope != models.TokenScopeProvision {
		return web.Abortf(http.StatusForbidden, "Provision devices with a fleet's provisioning key.")
	}

	form, err := r.Validate[StoreProvision]()
	if err != nil {
		return web.Fail(err)
	}

	fleet, err := middleware.Scoped[models.Fleet](r).First(r)
	if err != nil {
		return web.Fail(err)
	}

	device, token, err := actions.ProvisionDevice(r, fleet, actions.ProvisionInput{
		HardwareID:      form.HardwareID,
		Name:            form.Name,
		Platform:        form.Platform,
		FirmwareVersion: form.FirmwareVersion,
	})
	if errors.Is(err, actions.ErrDeviceDenied) {
		return web.Abortf(http.StatusForbidden, "%s", err.Error())
	}
	if errors.Is(err, actions.ErrDeviceOtherFleet) {
		return web.Abortf(http.StatusConflict, "%s", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{
		"device":   device,
		"token":    token,
		"approval": device.Approval,
	})
}
