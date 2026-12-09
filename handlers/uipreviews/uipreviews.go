package uipreviews

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"

	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/screenpreviews"
	"app/middleware"
	"app/models"
	"app/uipreview"
)

// StorePreview draws a spec without sending it anywhere: on display, or on a
// device's screen with its live values. taps are [x, y] points pressed in
// order; sent then lists what they did (function calls, writes, ui.events).
type StorePreview struct {
	Spec    any                `json:"spec"`
	Display *uipreview.Display `json:"display"`
	Device  int64              `json:"device"`
	Screen  string             `json:"screen"`
	Values  map[string]any     `json:"values"`
	Taps    [][2]int           `json:"taps"`
	Scale   int                `json:"scale"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[StorePreview]()
	if err != nil {
		return web.Fail(err)
	}
	var invalid validation.Errors
	if form.Spec == nil {
		invalid.Add("spec", "The spec to draw is required.")
		return web.InvalidErrors(invalid)
	}
	spec, _ := json.Marshal(form.Spec)

	display := uipreview.Display{Width: 320, Height: 240, Depth: 16, Touch: true, Kind: "tft"}
	values := map[string]any{}
	if form.Device != 0 {
		device, err := middleware.Scoped[models.Device](r).Find(r, form.Device)
		if err != nil {
			return web.Abortf(http.StatusNotFound, "device not found")
		}
		name := form.Screen
		if name == "" {
			name = "main"
		}
		screen, err := middleware.Scoped[models.DeviceScreen](r).WhereEq("device_id", device.ID).WhereEq("display", name).First(r)
		if err != nil {
			return web.Abortf(http.StatusNotFound, "device %d has no screen %q", device.ID, name)
		}
		display = actions.ScreenDisplay(screen)
		if values, err = actions.LoadVariablesMap(r, device.ID); err != nil {
			return web.Fail(err)
		}
	}
	if form.Display != nil {
		display = *form.Display
	}
	maps.Copy(values, form.Values)

	errs, warnings := uipreview.CheckSpec(spec)
	if len(errs) > 0 {
		for _, e := range errs {
			invalid.Add("spec", e)
		}
		return web.InvalidErrors(invalid)
	}
	steps := make([]uipreview.Step, len(form.Taps))
	for i := range form.Taps {
		steps[i] = uipreview.Step{Tap: &form.Taps[i]}
	}
	res, err := uipreview.Render(r, spec, display, values, steps...)
	if errors.Is(err, uipreview.ErrSpec) {
		invalid.Add("spec", err.Error())
		return web.InvalidErrors(invalid)
	}
	if err != nil {
		return web.Fail(err)
	}
	res.Warnings = append(warnings, res.Warnings...)
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	extra := map[string]any{}
	if len(steps) > 0 {
		extra["sent"] = res.Sent
	}

	return web.JSON(screenpreviews.Body(res, display, form.Scale, extra))
}
