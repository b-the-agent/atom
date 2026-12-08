package tokens

import (
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type StoreToken struct {
	Name     string `json:"name"`
	Scope    string `json:"scope"`
	DeviceID *int64 `json:"device_id"`
}

func (f *StoreToken) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Scope, rule.In(models.TokenScopeAdmin, models.TokenScopeFleet, models.TokenScopeDevice)),
	)
}

func Index(r *web.Request) *web.Response {
	items, err := middleware.Scoped[models.APIToken](r).OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"tokens": items})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreToken]()
	if err != nil {
		return web.Fail(err)
	}

	scope := form.Scope
	if scope == "" {
		scope = models.TokenScopeAdmin
	}

	if (scope == models.TokenScopeDevice) != (form.DeviceID != nil) {
		return web.Invalid("device_id", "A device token needs a device, and only a device token takes one.")
	}
	if form.DeviceID != nil {
		owned, err := middleware.Scoped[models.Device](r).WhereEq("id", *form.DeviceID).Exists(r)
		if err != nil {
			return web.Fail(err)
		}
		if !owned {
			return web.Invalid("device_id", "The selected device is invalid.")
		}
	}

	caller := middleware.CallerFrom(r)

	token, plaintext, err := actions.CreateToken(r, caller.Team.ID, form.Name, scope, form.DeviceID, caller.Grantor())
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{
		"token":     token,
		"plaintext": plaintext,
	})
}

func Destroy(r *web.Request) *web.Response {
	token, err := middleware.Scoped[models.APIToken](r).FromRoute(r, "token")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &token); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
