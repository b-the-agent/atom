// Package connectorrequests lists the calls made through a team's
// connectors in the last 35 days.
package connectorrequests

import (
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

type RequestQuery struct {
	Connector string `json:"connector"`
	Limit     int    `json:"limit"`
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[RequestQuery]()
	if err != nil {
		return web.Fail(err)
	}

	q := middleware.Scoped[models.ConnectorRequest](r).OrderByDesc("id").Limit(min(max(query.Limit, 1), 200))
	if query.Limit == 0 {
		q = q.Limit(50)
	}
	if query.Connector != "" {
		connector, err := middleware.Scoped[models.Connector](r).WhereEq("name", query.Connector).First(r)
		if err != nil {
			return web.Fail(err)
		}
		q = q.WhereEq("connector_id", connector.ID)
	}

	items, err := q.Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"requests": items})
}
