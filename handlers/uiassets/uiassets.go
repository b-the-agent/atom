package uiassets

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"regexp"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

const maxAssetBytes = 2 << 20

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

type StoreAsset struct {
	Name string      `json:"name"`
	File *web.Upload `json:"file"`
}

func Index(r *web.Request) *web.Response {
	assets, err := middleware.Scoped[models.UIAsset](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"assets": assets})
}

// Store uploads a PNG, JPEG or GIF for image elements, replacing the asset of
// the same name. Devices get it resized for their panel.
func Store(r *web.Request) *web.Response {
	if middleware.CallerFrom(r).Fleet != "" {
		return web.Abortf(http.StatusForbidden, "UI assets are shared by the whole team, so a fleet token cannot change them.")
	}
	form, err := r.Bind[StoreAsset]()
	if err != nil {
		return web.Fail(err)
	}
	var invalid validation.Errors
	if !namePattern.MatchString(form.Name) {
		invalid.Add("name", "An asset name is 1 to 64 letters, digits, _ . or -.")
	}
	if form.File == nil {
		invalid.Add("file", "Upload the image as file.")
	}
	if len(invalid) > 0 {
		return web.InvalidErrors(invalid)
	}
	src, err := form.File.Open()
	if err != nil {
		return web.Fail(err)
	}
	defer src.Close()
	data, err := io.ReadAll(io.LimitReader(src, maxAssetBytes+1))
	if err != nil {
		return web.Fail(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || len(data) > maxAssetBytes {
		invalid.Add("file", "The file must be a PNG, JPEG or GIF of at most 2 MB.")
		return web.InvalidErrors(invalid)
	}
	if cfg.Width*cfg.Height > actions.MaxAssetPixels {
		invalid.Add("file", fmt.Sprintf("The image is %dx%d; at most %d pixels in all.", cfg.Width, cfg.Height, actions.MaxAssetPixels))
		return web.InvalidErrors(invalid)
	}

	caller := middleware.CallerFrom(r)
	values := db.Values{"content_type": "image/" + format, "width": cfg.Width, "height": cfg.Height, "size_bytes": len(data), "data": data}
	asset, err := middleware.Scoped[models.UIAsset](r).WhereEq("name", form.Name).First(r)
	var notFound *db.NotFoundError
	switch {
	case errors.As(err, &notFound):
		asset = models.UIAsset{TeamID: caller.Team.ID, Name: form.Name, ContentType: "image/" + format, Width: cfg.Width, Height: cfg.Height, SizeBytes: len(data), Data: data}
		err = model.Create(r, &asset)
	case err == nil:
		err = model.Update(r, &asset, values)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{"asset": asset})
}

func Destroy(r *web.Request) *web.Response {
	asset, err := middleware.Scoped[models.UIAsset](r).WhereEq("name", r.PathValue("asset")).First(r)
	if err != nil {
		return web.Abortf(http.StatusNotFound, "no UI asset named %q", r.PathValue("asset"))
	}
	if err := model.Delete(r, &asset); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
