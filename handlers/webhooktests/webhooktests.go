// Package webhooktests sends a signed webhook.test notice to one endpoint.
package webhooktests

import (
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/webhooks"
)

func Store(r *web.Request) *web.Response {
	hook, err := webhooks.Find(r)
	if err != nil {
		return web.Fail(err)
	}
	delivery, err := actions.TestWebhook(r, hook)
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{"delivery": delivery})
}
