package devicesignals

import (
	"net/http"

	"go.laravel.com/web"

	"app/middleware"
	"app/models"
	"app/services"
)

type UpdateSignal struct {
	Signal bool `json:"signal"`
}

// Update starts or stops a device's identify blink, like Particle's signal.
func Update(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	input, err := r.Bind[UpdateSignal]()
	if err != nil {
		return web.Fail(err)
	}

	sent := services.From(r).Bus.SendToDevice(device.ID, map[string]any{
		"type":   "device.signal",
		"signal": input.Signal,
	})
	if !sent {
		return web.Abortf(http.StatusServiceUnavailable, "device is offline")
	}

	return web.JSON(map[string]any{"device_id": device.ID, "signal": input.Signal})
}
