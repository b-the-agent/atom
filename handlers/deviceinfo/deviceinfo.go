package deviceinfo

import (
	"net/http"

	"go.laravel.com/web"

	"app/middleware"
	"app/models"
	"app/services"
)

// Store asks the connected device to report its info now. The answer
// arrives over the event hub as a device.info frame, not in this response.
func Store(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	if !services.From(r).Bus.RequestInfo(device.ID) {
		return web.JSON(map[string]any{"error": "device is offline"}).WithStatus(http.StatusServiceUnavailable)
	}

	return web.JSON(map[string]any{"requested": true}).WithStatus(http.StatusAccepted)
}
