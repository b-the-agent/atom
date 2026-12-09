package devicescreens

import (
	"encoding/json"
	"errors"
	"net/http"

	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
	"app/services"
)

// UpdateScreen replaces the spec (spec) or patches it (ops, RFC 6902).
// revision, when set, refuses the change if the screen moved on since.
type UpdateScreen struct {
	Spec     any   `json:"spec"`
	Ops      any   `json:"ops"`
	Revision *int  `json:"revision"`
	Pin      *bool `json:"pin"`
}

func Index(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}
	screens, err := middleware.Scoped[models.DeviceScreen](r).WhereEq("device_id", device.ID).OrderBy("display").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"screens": screens, "online": services.From(r).Bus.IsDeviceOnline(device.ID)})
}

func Show(r *web.Request) *web.Response {
	device, screen, resp := Find(r)
	if resp != nil {
		return resp
	}

	return web.JSON(map[string]any{"screen": screen, "online": services.From(r).Bus.IsDeviceOnline(device.ID)})
}

func Update(r *web.Request) *web.Response {
	device, screen, resp := Find(r)
	if resp != nil {
		return resp
	}
	form, err := r.Bind[UpdateScreen]()
	if err != nil {
		return web.Fail(err)
	}
	hasSpec := form.Spec != nil
	hasOps := form.Ops != nil
	if hasSpec == hasOps {
		var invalid validation.Errors
		invalid.Add("spec", "Send either spec, to replace the screen's spec, or ops, to patch it.")
		return web.InvalidErrors(invalid)
	}
	change := actions.ScreenChange{Revision: form.Revision, Pin: form.Pin}
	if hasSpec {
		change.Spec, _ = json.Marshal(form.Spec)
	} else {
		change.Ops, _ = json.Marshal(form.Ops)
	}

	result, err := actions.UpdateScreen(r, device, screen, change)
	if resp := Failure(err); resp != nil {
		return resp
	}

	return web.JSON(result)
}

// Destroy drops Atom's spec, so the device shows its firmware's own again.
func Destroy(r *web.Request) *web.Response {
	device, screen, resp := Find(r)
	if resp != nil {
		return resp
	}
	result, err := actions.ResetScreen(r, device, screen)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(result)
}

// Find loads the route's device and its screen {screen}, a display id such as main.
func Find(r *web.Request) (models.Device, models.DeviceScreen, *web.Response) {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return models.Device{}, models.DeviceScreen{}, web.Fail(err)
	}
	screen, err := middleware.Scoped[models.DeviceScreen](r).
		WhereEq("device_id", device.ID).WhereEq("display", r.PathValue("screen")).First(r)
	if err != nil {
		return device, models.DeviceScreen{}, web.Abortf(http.StatusNotFound,
			"device %d has no screen %q; a device reports its screens when it connects", device.ID, r.PathValue("screen"))
	}

	return device, screen, nil
}

// Failure turns a screen change's error into a response, or nil when there is none.
func Failure(err error) *web.Response {
	var specErr *actions.SpecError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &specErr):
		var invalid validation.Errors
		for _, p := range specErr.Problems {
			invalid.Add("spec", p)
		}
		return web.InvalidErrors(invalid)
	case errors.Is(err, actions.ErrScreenRevision), errors.Is(err, actions.ErrScreenOffline):
		return web.Abortf(http.StatusConflict, "%s", err.Error())
	default:
		return web.Fail(err)
	}
}
