package releasebinaries

import (
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

func Show(r *web.Request) *web.Response {
	release, err := middleware.Scoped[models.FirmwareRelease](r).FromRoute(r, "release")
	if db.IsNotFound(err) {
		release, err = sentToDevice(r)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.DiskFile(storage.Use("local"), release.StoragePath).
		WithHeader("Content-Type", "application/octet-stream").
		WithHeader("Content-Length", strconv.FormatInt(release.SizeBytes, 10)).
		WithHeader("X-Firmware-SHA256", release.SHA256).
		WithHeader("X-Firmware-Version", release.Version)
}

// sentToDevice finds a release from another fleet that a fleet-confined
// device was told to install, such as one flashed to it by hand.
func sentToDevice(r *web.Request) (models.FirmwareRelease, error) {
	caller := middleware.CallerFrom(r)
	id, err := strconv.ParseInt(r.PathValue("release"), 10, 64)
	if caller.Token == nil || caller.Token.DeviceID == nil || err != nil {
		return models.FirmwareRelease{}, &db.NotFoundError{Table: "firmware_releases"}
	}

	sent, err := model.Query[models.OTADeployment]().
		WhereEq("team_id", caller.Team.ID).
		WhereEq("device_id", *caller.Token.DeviceID).
		WhereEq("release_id", id).
		Exists(r)
	if err != nil {
		return models.FirmwareRelease{}, err
	}
	if !sent {
		return models.FirmwareRelease{}, &db.NotFoundError{Table: "firmware_releases"}
	}

	return model.Query[models.FirmwareRelease]().WhereEq("team_id", caller.Team.ID).Find(r, id)
}
