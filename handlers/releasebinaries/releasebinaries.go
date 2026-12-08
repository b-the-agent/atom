package releasebinaries

import (
	"strconv"

	"go.laravel.com/storage"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

func Show(r *web.Request) *web.Response {
	release, err := middleware.Scoped[models.FirmwareRelease](r).FromRoute(r, "release")
	if err != nil {
		return web.Fail(err)
	}

	return web.DiskFile(storage.Use("local"), release.StoragePath).
		WithHeader("Content-Type", "application/octet-stream").
		WithHeader("Content-Length", strconv.FormatInt(release.SizeBytes, 10)).
		WithHeader("X-Firmware-SHA256", release.SHA256).
		WithHeader("X-Firmware-Version", release.Version)
}
