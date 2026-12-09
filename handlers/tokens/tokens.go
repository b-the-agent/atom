package tokens

import (
	"net/http"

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
	FleetID  *int64 `json:"fleet_id"`
}

func (f *StoreToken) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Scope, rule.In(models.TokenScopeAdmin, models.TokenScopeFleet, models.TokenScopeDevice, models.TokenScopeProvision)),
	)
}

func Index(r *web.Request) *web.Response {
	items, err := middleware.Scoped[models.APIToken](r).With("fleet").OrderByDesc("id").Get(r)
	for i := range items {
		items[i].Hydrate()
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"tokens": items})
}

func Store(r *web.Request) *web.Response {
	// A token made here has no permissions, so an app would reach past its own.
	if middleware.CallerFrom(r).Narrowed() {
		return web.Abortf(http.StatusForbidden, "apps can't create API tokens")
	}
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

	if scope == models.TokenScopeProvision && form.FleetID == nil {
		return web.Invalid("fleet_id", "A provisioning key needs the fleet its devices join.")
	}
	if form.FleetID != nil {
		if scope != models.TokenScopeFleet && scope != models.TokenScopeProvision {
			return web.Invalid("fleet_id", "Only fleet tokens and provisioning keys belong to a fleet.")
		}
		owned, err := middleware.Scoped[models.Fleet](r).WhereEq("id", *form.FleetID).Exists(r)
		if err != nil {
			return web.Fail(err)
		}
		if !owned {
			return web.Invalid("fleet_id", "The selected fleet is invalid.")
		}
	}

	caller := middleware.CallerFrom(r)

	token, plaintext, err := actions.IssueToken(r, models.APIToken{
		TeamID:    caller.Team.ID,
		Name:      form.Name,
		Scope:     scope,
		DeviceID:  form.DeviceID,
		FleetID:   form.FleetID,
		CreatedBy: caller.Grantor(),
	})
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
