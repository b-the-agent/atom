package teaminvitations

import (
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type Invite struct {
	Role string `json:"role"`
}

func (f *Invite) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Role, rule.Required, rule.In(models.RoleAdmin, models.RoleMember)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Invite]()
	if err != nil {
		return web.Fail(err)
	}

	caller := middleware.CallerFrom(r)

	_, plaintext, err := actions.CreateInvitation(r, caller.Team.ID, caller.User, form.Role)
	if err != nil {
		return web.Fail(err)
	}

	link, err := urls.Route(r, "invitations.accept", "token", plaintext)
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "invitationLink", link)

	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	invitation, err := middleware.Scoped[models.TeamInvitation](r).FromRoute(r, "invitation")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &invitation); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
