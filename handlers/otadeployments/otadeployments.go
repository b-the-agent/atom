package otadeployments

import (
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type IndexQuery struct {
	DeviceID  *int64 `json:"device_id"`
	ReleaseID *int64 `json:"release_id"`
	Limit     int    `json:"limit"`
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}

	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}

	q := middleware.Scoped[models.OTADeployment](r)
	if query.DeviceID != nil {
		q = q.WhereEq("device_id", *query.DeviceID)
	}
	if query.ReleaseID != nil {
		q = q.WhereEq("release_id", *query.ReleaseID)
	}

	items, err := q.OrderByDesc("id").Limit(limit).Get(r)
	if err != nil {
		return web.Fail(err)
	}

	if err := actions.HydrateDeployments(r, items); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"deployments": items})
}
