package releases

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type IndexQuery struct {
	Fleet    string `json:"fleet"`
	Platform string `json:"platform"`
}

type StoreRelease struct {
	Version  string      `json:"version"`
	Platform string      `json:"platform"`
	Fleet    string      `json:"fleet"`
	Notes    string      `json:"notes"`
	File     *web.Upload `json:"file"`
	Binary   *web.Upload `json:"binary"`
}

func (f *StoreRelease) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Version, rule.Required, rule.Max(64)),
		rule.Field(&f.Platform, rule.Max(80)),
		rule.Field(&f.Fleet, rule.Max(80), rule.Regex(models.FleetNamePattern)),
	)
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}

	q := middleware.Scoped[models.FirmwareRelease](r)
	if query.Fleet != "" {
		q = q.WhereEq("fleet", query.Fleet)
	}
	if query.Platform != "" {
		q = q.WhereEq("platform", query.Platform)
	}

	items, err := q.OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"releases": items})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreRelease]()
	if err != nil {
		return web.Fail(err)
	}

	upload := form.File
	if upload == nil {
		upload = form.Binary
	}
	if upload == nil {
		return web.JSON(map[string]any{
			"message": "firmware binary file is required",
		}).WithStatus(http.StatusUnprocessableEntity)
	}

	uid, err := actions.GenerateReleaseUID()
	if err != nil {
		return web.Fail(err)
	}

	src, err := upload.Open()
	if err != nil {
		return web.Fail(err)
	}
	defer src.Close()

	hasher := sha256.New()
	counter := &countingReader{r: io.TeeReader(src, hasher)}
	storagePath := "firmware/" + uid + ".bin"

	disk := storage.Use("local")
	if err := disk.WriteStream(r, storagePath, counter); err != nil {
		return web.Fail(err)
	}

	platform := form.Platform
	if platform == "" {
		platform = "esp32"
	}
	caller := middleware.CallerFrom(r)
	fleetName, ok := caller.InFleet(form.Fleet)
	if !ok {
		return web.Abortf(http.StatusForbidden, "This token can only upload releases to fleet %s.", caller.Fleet)
	}
	fleet, err := actions.EnsureFleet(r, caller.Team.ID, fleetName)
	if err != nil {
		_ = disk.Delete(r, storagePath)
		return web.Fail(err)
	}
	filename := upload.Name
	if filename == "" {
		filename = uid + ".bin"
	}

	release := models.FirmwareRelease{
		TeamID:      middleware.CallerFrom(r).Team.ID,
		UID:         uid,
		Version:     form.Version,
		Platform:    platform,
		Fleet:       fleet.Name,
		Filename:    filename,
		StoragePath: storagePath,
		SHA256:      hex.EncodeToString(hasher.Sum(nil)),
		SizeBytes:   counter.n,
		Notes:       form.Notes,
	}
	if err := model.Create(r, &release); err != nil {
		_ = disk.Delete(r, storagePath)
		return web.Fail(err)
	}

	return web.Created(map[string]any{"release": release})
}

func Show(r *web.Request) *web.Response {
	release, err := middleware.Scoped[models.FirmwareRelease](r).FromRoute(r, "release")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"release": release})
}

func Destroy(r *web.Request) *web.Response {
	release, err := middleware.Scoped[models.FirmwareRelease](r).FromRoute(r, "release")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &release); err != nil {
		return web.Fail(err)
	}

	if release.StoragePath != "" {
		_ = storage.Use("local").Delete(r, release.StoragePath)
	}

	return web.NoContent()
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}
