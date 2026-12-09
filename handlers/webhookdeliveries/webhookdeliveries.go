// Package webhookdeliveries lists what Atom sent an endpoint and how it went.
package webhookdeliveries

import (
	"go.laravel.com/web"

	"app/handlers/webhooks"
	"app/middleware"
	"app/models"
)

type IndexQuery struct {
	Limit int `json:"limit"`
}

func Index(r *web.Request) *web.Response {
	hook, err := webhooks.Find(r)
	if err != nil {
		return web.Fail(err)
	}
	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}
	limit := query.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	items, err := middleware.Scoped[models.WebhookDelivery](r).
		WhereEq("webhook_id", hook.ID).
		OrderByDesc("id").
		Limit(limit).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"deliveries": items})
}
