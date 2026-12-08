package devicevariables

import (
	"net/http"

	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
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

	return web.JSON(map[string]any{
		"key":   key,
		"value": val,
	})
}
