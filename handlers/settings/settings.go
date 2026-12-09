package settings

import (
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

func Show(r *web.Request) *web.Response {
	caller := middleware.CallerFrom(r)

	members, err := middleware.Scoped[models.TeamMember](r).With("user").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	props := inertia.Props{
		"members":   members,
		"canManage": caller.Can(middleware.Manage),
	}
	if !caller.Can(middleware.Manage) {
		return inertia.Render("Settings", props)
	}

	props["invitations"], err = middleware.Scoped[models.TeamInvitation](r).
		Where("expires_at", ">", date.Now(r)).
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	tokens, err := middleware.Scoped[models.APIToken](r).
		With("device", "fleet").
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for i := range tokens {
		tokens[i].Hydrate()
	}
	props["tokens"] = tokens

	props["fleets"], err = middleware.Scoped[models.Fleet](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	webhooks, err := middleware.Scoped[models.Webhook](r).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for i := range webhooks {
		webhooks[i].Hydrate()
	}
	props["webhooks"] = webhooks

	return inertia.Render("Settings", props)
}
