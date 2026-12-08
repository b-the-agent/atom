package rollouts

import (
	"fmt"
	"net/http"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type IndexQuery struct {
	Status    string `json:"status"`
	ReleaseID *int64 `json:"release_id"`
	Limit     int    `json:"limit"`
}

type StoreRollout struct {
	ReleaseID int64              `json:"release_id"`
	Fleet     string             `json:"fleet"`
	Waves     []actions.WaveSpec `json:"waves"`
}

func (f *StoreRollout) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ReleaseID, rule.Required, rule.Min(1)),
		rule.Field(&f.Fleet, rule.Max(80)),
		rule.Field(&f.Waves, rule.Required, rule.Max(20)),
	)
}

type ShowQuery struct {
	// Wait holds the request up to this many seconds while the rollout is
	// running, so a CLI or agent can block until it needs attention. It stays
	// under the 30-second route timeout.
	Wait int `json:"wait"`
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}

	limit := query.Limit
	if limit <= 0 || limit > 100 {
		limit = 25
	}

	q := middleware.Scoped[models.Rollout](r)
	if query.Status != "" {
		q = q.WhereEq("status", query.Status)
	}
	if query.ReleaseID != nil {
		q = q.WhereEq("release_id", *query.ReleaseID)
	}

	items, err := q.OrderByDesc("id").Limit(limit).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for i := range items {
		full, err := actions.LoadRollout(r, items[i].ID)
		if err != nil {
			return web.Fail(err)
		}
		items[i] = full
	}

	return web.JSON(map[string]any{"rollouts": items})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreRollout]()
	if err != nil {
		return web.Fail(err)
	}

	release, err := middleware.Scoped[models.FirmwareRelease](r).Find(r, form.ReleaseID)
	if err != nil {
		return web.Fail(err)
	}

	waves, err := actions.ValidateWaves(form.Waves)
	if err != nil {
		return web.JSON(map[string]any{
			"message": err.Error(),
			"errors":  map[string][]string{"waves": {err.Error()}},
		}).WithStatus(http.StatusUnprocessableEntity)
	}

	fleet, ok := middleware.CallerFrom(r).InFleet(form.Fleet)
	if !ok {
		return web.Abortf(http.StatusForbidden, "This token can only roll out to fleet %s.", fleet)
	}
	if fleet == "" {
		fleet = release.Fleet
	}

	busy, err := middleware.Scoped[models.Rollout](r).
		WhereEq("fleet", fleet).
		WhereIn("status", []string{models.RolloutStatusRunning, models.RolloutStatusWaiting, models.RolloutStatusHalted}).
		First(r)
	if err == nil {
		return web.JSON(map[string]any{
			"message": fmt.Sprintf("Rollout %d is still %s in fleet %s; continue or abort it first.", busy.ID, busy.Status, fleet),
		}).WithStatus(http.StatusConflict)
	}

	caller := middleware.CallerFrom(r)
	rollout, err := actions.CreateRollout(r, caller.Team.ID, release, fleet, waves, caller.Name())
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{"rollout": rollout})
}

func Show(r *web.Request) *web.Response {
	rollout, err := middleware.Scoped[models.Rollout](r).FromRoute(r, "rollout")
	if err != nil {
		return web.Fail(err)
	}
	query, err := r.Query[ShowQuery]()
	if err != nil {
		return web.Fail(err)
	}

	deadline := time.Now().Add(time.Duration(min(max(query.Wait, 0), 25)) * time.Second)
	for rollout.Status == models.RolloutStatusRunning && time.Now().Before(deadline) {
		select {
		case <-r.Context().Done():
			return web.Fail(r.Context().Err())
		case <-time.After(time.Second):
		}
		if rollout, err = middleware.Scoped[models.Rollout](r).Find(r, rollout.ID); err != nil {
			return web.Fail(err)
		}
	}

	full, err := actions.LoadRollout(r, rollout.ID)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"rollout": full})
}
