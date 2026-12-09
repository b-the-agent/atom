package screenpreviews

import (
	"encoding/base64"

	"go.laravel.com/web"

	"app/actions"
	"app/handlers/devicescreens"
	"app/uipreview"
)

type ShowQuery struct {
	Scale int `json:"scale"`
}

// Show draws what the screen shows now, with the device's latest variable values.
func Show(r *web.Request) *web.Response {
	device, screen, resp := devicescreens.Find(r)
	if resp != nil {
		return resp
	}
	query, err := r.Query[ShowQuery]()
	if err != nil {
		return web.Fail(err)
	}
	values, err := actions.LoadVariablesMap(r, device.ID)
	if err != nil {
		return web.Fail(err)
	}
	display := actions.ScreenDisplay(screen)
	res, err := uipreview.Render(r, screen.Spec.V, display, values)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(Body(res, display, query.Scale, map[string]any{"revision": screen.Revision}))
}

// Body is a preview response: the PNG (base64, which MCP shows as an image),
// the size it was drawn at, where elements landed and what looks wrong.
func Body(res uipreview.Result, display uipreview.Display, scale int, extra map[string]any) map[string]any {
	if scale < 1 || scale > 8 {
		scale = uipreview.Scale(display)
	}
	body := map[string]any{
		"image":    map[string]any{"type": "image/png", "data": base64.StdEncoding.EncodeToString(uipreview.PNG(res.Image, scale))},
		"display":  display,
		"scale":    scale,
		"warnings": res.Warnings,
		"boxes":    res.Boxes,
	}
	for k, v := range extra {
		body[k] = v
	}
	return body
}
