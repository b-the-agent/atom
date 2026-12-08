package devicecommands

import (
	"net/http"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type StoreCommand struct {
	Command string `json:"command"`
}

func (f *StoreCommand) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Command, rule.Required, rule.In(actions.DeviceCommands...)),
	)
}

// Store sends a device a command such as reset or safe_mode.
func Store(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[StoreCommand]()
	if err != nil {
		return web.Fail(err)
	}

	cmd, sent, err := actions.SendDeviceCommand(r, device, form.Command)
	if err != nil {
		return web.Fail(err)
	}
	if !sent {
		return web.Abortf(http.StatusServiceUnavailable, "device is offline")
	}

	return web.JSON(map[string]any{
		"device_id":  device.ID,
		"command":    form.Command,
		"command_id": cmd.UID,
		"status":     cmd.Status,
	}).WithStatus(http.StatusAccepted)
}

// Index lists a device's recent commands, newest first, with what the device answered.
func Index(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	items, err := middleware.Scoped[models.DeviceCommand](r).
		WhereEq("device_id", device.ID).
		OrderByDesc("id").
		Limit(50).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"commands": items})
}
