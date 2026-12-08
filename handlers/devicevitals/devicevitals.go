package devicevitals

import (
	"encoding/json"
	"net/http"

	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type IndexQuery struct {
	Limit int `json:"limit"`
}

func Index(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)

	items, err := middleware.Scoped[models.DeviceVital](r).
		WhereEq("device_id", device.ID).
		OrderByDesc("id").
		Limit(limit).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for i := range items {
		items[i].Payload = json.RawMessage(items[i].PayloadJSON)
	}

	return web.JSON(map[string]any{"vitals": items})
}

// Store asks an online device to send its vitals now; they arrive as an
// atom/device/diagnostics/update event.
func Store(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	_, sent, err := actions.SendDeviceCommand(r, device, "vitals")
	if err != nil {
		return web.Fail(err)
	}
	if !sent {
		return web.Abortf(http.StatusServiceUnavailable, "device is offline")
	}

	return web.JSON(map[string]any{"device_id": device.ID, "requested": true}).WithStatus(http.StatusAccepted)
}
