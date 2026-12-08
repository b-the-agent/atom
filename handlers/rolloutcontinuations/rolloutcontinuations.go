// Package rolloutcontinuations passes a rollout's current wave on someone's
// say-so: a wave waiting on its manual check, or a halted one they accept.
package rolloutcontinuations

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

type StoreContinuation struct {
	Note string `json:"note"`
}

func (f *StoreContinuation) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Note, rule.Max(2000)))
}

func Store(r *web.Request) *web.Response {
	rollout, err := middleware.Scoped[models.Rollout](r).FromRoute(r, "rollout")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[StoreContinuation]()
	if err != nil {
		return web.Fail(err)
	}

	updated, err := actions.ContinueRollout(r, rollout.ID, middleware.CallerFrom(r).Name(), form.Note)
	if errors.Is(err, actions.ErrRolloutNotWaiting) {
		return web.JSON(map[string]any{
			"message": "This rollout is " + rollout.Status + "; only a waiting or halted rollout can continue.",
		}).WithStatus(http.StatusConflict)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"rollout": updated})
}
