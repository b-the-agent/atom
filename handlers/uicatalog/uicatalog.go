package uicatalog

import (
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
	"app/uipreview"
)

type ShowQuery struct {
	Device int64 `json:"device"`
}

// Show describes what a screen spec can hold, and how to design one, for
// people and agents. With device, it adds that device's displays.
func Show(r *web.Request) *web.Response {
	query, err := r.Query[ShowQuery]()
	if err != nil {
		return web.Fail(err)
	}
	body := map[string]any{
		"guide":          uipreview.Guide,
		"elements":       uipreview.Catalog,
		"common_props":   uipreview.CommonProps,
		"actions":        uipreview.Actions,
		"theme_keys":     uipreview.ThemeKeys,
		"colors":         uipreview.ColorNames,
		"icons":          uipreview.Icons,
		"max_spec_bytes": uipreview.MaxSpecBytes,
	}
	if query.Device != 0 {
		device, err := middleware.Scoped[models.Device](r).Find(r, query.Device)
		if err != nil {
			return web.Fail(err)
		}
		screens, err := middleware.Scoped[models.DeviceScreen](r).WhereEq("device_id", device.ID).Get(r)
		if err != nil {
			return web.Fail(err)
		}
		displays := []map[string]any{}
		for _, s := range screens {
			displays = append(displays, map[string]any{"screen": s.Display, "info": s.Info.V, "revision": s.Revision, "pinned": s.Pinned})
		}
		body["displays"] = displays
	}

	return web.JSON(body)
}
