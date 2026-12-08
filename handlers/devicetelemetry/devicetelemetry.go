package devicetelemetry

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
	Minutes int `json:"minutes"`
}

func (q *IndexQuery) Rules() validation.Rules {
	return validation.For(q,
		rule.Field(&q.Minutes, rule.In(0, 15, 60)),
	)
}

func Index(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}
	window := 15 * time.Minute
	if query.Minutes == 60 {
		window = time.Hour
	}

	telemetry, err := actions.ReadDeviceTelemetry(r, device.ID, window, date.Now(r))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(telemetry)
}
