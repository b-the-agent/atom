package variablehistory

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type IndexQuery struct {
	Hours int `json:"hours"`
}

func (q *IndexQuery) Rules() validation.Rules {
	return validation.For(q,
		rule.Field(&q.Hours, rule.Min(1), rule.Max(168)),
	)
}

// Index charts a numeric or on/off variable over the last hours (24 by
// default, at most a week) in 60 buckets.
func Index(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}
	query := IndexQuery{Hours: 24}
	if err := r.QueryInto(&query); err != nil {
		return web.Fail(err)
	}

	history, err := actions.ReadVariableHistory(r, device.ID, r.PathValue("key"), time.Duration(query.Hours)*time.Hour, date.Now(r))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(history)
}
