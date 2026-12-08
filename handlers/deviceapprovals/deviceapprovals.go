// Package deviceapprovals approves or denies devices that provisioned
// themselves, like Particle's product quarantine.
package deviceapprovals

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type UpdateApproval struct {
	Approval string `json:"approval"`
}

func (f *UpdateApproval) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Approval, rule.Required, rule.In(models.ApprovalApproved, models.ApprovalDenied)),
	)
}

func Update(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateApproval]()
	if err != nil {
		return web.Fail(err)
	}

	if err := actions.SetDeviceApproval(r, &device, form.Approval); err != nil {
		return web.Fail(err)
	}
	if err := actions.HydrateDevice(r, &device); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"device": device})
}
