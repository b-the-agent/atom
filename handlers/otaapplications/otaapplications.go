// Package otaapplications tells a device to install an update it has staged
// now, overriding its own update policy such as waiting for idle.
package otaapplications

import (
	"net/http"

	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	dep, err := middleware.Scoped[models.OTADeployment](r).FromRoute(r, "deployment")
	if err != nil {
		return web.Fail(err)
	}
	if dep.Status != models.OTAStatusStaged {
		return web.JSON(map[string]any{
			"message": "The device has not staged this update; it is " + dep.Status + ".",
		}).WithStatus(http.StatusConflict)
	}

	return web.JSON(map[string]any{"sent": actions.ApplyOTADeployment(r, dep)})
}
