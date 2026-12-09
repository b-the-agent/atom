package publisheddashboardactions

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/web"

	"app/actions"
	"app/eventbus"
	"app/services"
)

// StoreAction is one device action a visitor triggers on a public dashboard.
type StoreAction struct {
	Action   string `json:"action"`
	Device   int64  `json:"device"`
	Function string `json:"function"`
	Arg      string `json:"arg"`
	Variable string `json:"variable"`
	Value    any    `json:"value"`
}

// Store runs a device action for anyone viewing an interactive public
// dashboard, but only a function or variable the dashboard's spec reaches on
// one of its devices.
func Store(r *web.Request) *web.Response {
	published, err := actions.LoadPublishedDashboard(r, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	if !published.Dashboard.Interactive {
		return web.Abortf(http.StatusForbidden, "this dashboard is view-only")
	}

	input, err := r.Bind[StoreAction]()
	if err != nil {
		return web.Fail(err)
	}
	device, known := published.Devices[input.Device]
	refs := published.Refs[input.Device]
	if !known {
		return web.Abort(http.StatusNotFound)
	}

	switch input.Action {
	case actions.ActionCallFunction:
		if !refs.CanCall(input.Function, input.Arg) {
			return web.Abort(http.StatusNotFound)
		}
		if len(input.Arg) > actions.MaxFunctionArg {
			return web.Abortf(http.StatusUnprocessableEntity, "function arguments are at most %d bytes", actions.MaxFunctionArg)
		}
		res, err := services.From(r).Bus.CallFunction(r, device.ID, input.Function, input.Arg, 10*time.Second)
		switch {
		case errors.Is(err, eventbus.ErrDeviceOffline):
			return web.Abortf(http.StatusServiceUnavailable, "device is offline")
		case errors.Is(err, eventbus.ErrFunctionTimeout):
			return web.Abortf(http.StatusGatewayTimeout, "the device did not answer")
		case err != nil:
			return web.Fail(err)
		}
		return web.JSON(map[string]any{"return_value": res.ReturnValue, "error": res.Error})

	case actions.ActionSetVariable:
		if !refs.Settable[input.Variable] {
			return web.Abort(http.StatusNotFound)
		}
		value, err := actions.UpsertVariable(r, device.ID, input.Variable, input.Value)
		if err != nil {
			return web.Abortf(http.StatusUnprocessableEntity, "%s", err.Error())
		}
		services.From(r).Bus.BroadcastDeviceUpdate(eventbus.DeviceUpdate{
			Fleet:     device.Fleet,
			TeamID:    device.TeamID,
			DeviceID:  device.ID,
			Variables: map[string]any{input.Variable: value},
		})
		return web.JSON(map[string]any{"value": value})
	}

	return web.Abortf(http.StatusUnprocessableEntity, "unknown action %q", input.Action)
}
