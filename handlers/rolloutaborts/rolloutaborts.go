// Package rolloutaborts stops a rollout for good.
package rolloutaborts

import (
	"errors"
	"net/http"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type StoreAbort struct {
	Note string `json:"note"`
}

func (f *StoreAbort) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Note, rule.Max(2000)))
}

func Store(r *web.Request) *web.Response {
	rollout, err := middleware.Scoped[models.Rollout](r).FromRoute(r, "rollout")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[StoreAbort]()
	if err != nil {
		return web.Fail(err)
	}

	updated, err := actions.AbortRollout(r, rollout.ID, middleware.CallerFrom(r).Name(), form.Note)
	if errors.Is(err, actions.ErrRolloutFinished) {
		return web.JSON(map[string]any{
			"message": "This rollout already " + rollout.Status + ".",
		}).WithStatus(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"rollout": updated})
}
