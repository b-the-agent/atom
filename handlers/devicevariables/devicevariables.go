package devicevariables

import (
	"net/http"
	"time"

	"go.laravel.com/web"

	"app/actions"
	"app/eventbus"
	"app/middleware"
	"app/models"
	"app/services"
)

type PutVariable struct {
	Value any `json:"value"`
}

func Index(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	vars, err := actions.LoadVariablesMap(r, device.ID)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"variables": vars})
}

// Show reads a variable from the device itself, as Particle's variable GET
// does, and falls back to the last value the device reported.
func Show(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	key := r.PathValue("key")
	reply, err := services.From(r).Bus.Request(r, device.ID, map[string]any{
		"type": "variable.get",
		"key":  key,
	}, 5*time.Second)
	if err == nil && reply.Error == "" {
		return web.JSON(map[string]any{"key": key, "value": reply.Value, "cached": false})
	}
	if err == nil {
		return web.Abortf(http.StatusUnprocessableEntity, "%s", reply.Error)
	}

	vars, loadErr := actions.LoadVariablesMap(r, device.ID)
	if loadErr != nil {
		return web.Fail(loadErr)
	}
	value, ok := vars[key]
	if !ok {
		return web.Abortf(http.StatusNotFound, "variable %q not found", key)
	}

	return web.JSON(map[string]any{"key": key, "value": value, "cached": true})
}

func Update(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	key := r.PathValue("key")
	if key == "" {
		return web.Abort(http.StatusBadRequest)
	}

	input, err := r.Bind[PutVariable]()
	if err != nil {
		return web.Fail(err)
	}

	val, err := actions.UpsertVariable(r, device.ID, key, input.Value)
	if err != nil {
		return web.Fail(err)
	}
	services.From(r).Bus.BroadcastDeviceUpdate(eventbus.DeviceUpdate{
		Fleet:     device.Fleet,
		TeamID:    device.TeamID,
		DeviceID:  device.ID,
		Variables: map[string]any{key: val},
	})

	return web.JSON(map[string]any{
		"key":   key,
		"value": val,
	})
}
