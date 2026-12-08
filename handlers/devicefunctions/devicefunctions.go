package devicefunctions

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/web"

	"app/actions"
	"app/eventbus"
	"app/middleware"
	"app/models"
	"app/services"
)

type InvokeFunction struct {
	Arg       string `json:"arg"`
	TimeoutMS int    `json:"timeout_ms"`
}

func Store(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	name := r.PathValue("name")
	if name == "" {
		return web.Abort(http.StatusBadRequest)
	}
	if len(name) > actions.MaxFunctionName {
		return web.Abortf(http.StatusUnprocessableEntity, "function names are at most %d bytes", actions.MaxFunctionName)
	}

	input, err := r.Bind[InvokeFunction]()
	if err != nil {
		return web.Fail(err)
	}
	if len(input.Arg) > actions.MaxFunctionArg {
		return web.Abortf(http.StatusUnprocessableEntity, "function arguments are at most %d bytes", actions.MaxFunctionArg)
	}

	timeout := 10 * time.Second
	if input.TimeoutMS > 0 {
		timeout = time.Duration(input.TimeoutMS) * time.Millisecond
		if timeout > 60*time.Second {
			timeout = 60 * time.Second
		}
	}

	res, err := services.From(r).Bus.CallFunction(r, device.ID, name, input.Arg, timeout)
	if err != nil {
		if errors.Is(err, eventbus.ErrDeviceOffline) {
			return web.JSON(map[string]any{
				"device_id": device.ID,
				"name":      name,
				"error":     "device is offline",
			}).WithStatus(http.StatusServiceUnavailable)
		}
		if errors.Is(err, eventbus.ErrFunctionTimeout) {
			return web.JSON(map[string]any{
				"call_id":   res.CallID,
				"device_id": device.ID,
				"name":      name,
				"error":     "function invocation timed out",
			}).WithStatus(http.StatusGatewayTimeout)
		}

		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"call_id":      res.CallID,
		"device_id":    device.ID,
		"name":         name,
		"return_value": res.ReturnValue,
		"error":        res.Error,
	})
}
