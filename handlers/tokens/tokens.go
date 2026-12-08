package tokens

import (
	"errors"
	"net/http"

	"go.laravel.com/db"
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
	items, err := model.Query[models.APIToken]().OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"tokens": items})
}

func Store(r *web.Request) *web.Response {
	count, err := model.Query[models.APIToken]().Count(r)
	if err != nil {
		return web.Fail(err)
	}

	if count > 0 {
		raw := middleware.ExtractBearerToken(r.Request)
		if raw == "" {
			return web.Abort(http.StatusUnauthorized)
		}

		caller, err := middleware.AuthenticateToken(r, raw)
		if err != nil {
			var notFound *db.NotFoundError
			if errors.As(err, &notFound) {
				return web.Abort(http.StatusUnauthorized)
			}
			return web.Fail(err)
		}
		if caller.Scope != models.TokenScopeAdmin {
			return web.Abort(http.StatusForbidden)
		}
	}

	form, err := r.Validate[StoreToken]()
	if err != nil {
		return web.Fail(err)
	}

	scope := form.Scope
	if scope == "" {
		scope = models.TokenScopeAdmin
	}

	token, plaintext, err := actions.CreateToken(r, form.Name, scope, form.DeviceID)
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{
		"token":     token,
		"plaintext": plaintext,
	})
}

func Destroy(r *web.Request) *web.Response {
	token, err := model.FromRoute[models.APIToken](r, "token")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &token); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
