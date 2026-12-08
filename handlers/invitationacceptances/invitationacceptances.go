package invitationacceptances

import (
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Create(r *web.Request) *web.Response {
	invitation, err := actions.FindInvitation(r, r.PathValue("token"))
	if errors.Is(err, actions.ErrInvitationInvalid) {
		return expired()
	}
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("auth/AcceptInvitation", inertia.Props{
		"team":  invitation.Team,
		"role":  invitation.Role,
		"token": r.PathValue("token"),
	})
}

func Store(r *web.Request) *web.Response {
	team, err := actions.AcceptInvitation(r, models.CurrentUser(r), r.PathValue("token"))
	if errors.Is(err, actions.ErrInvitationInvalid) {
		return expired()
	}
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "You joined "+team.Name+".")

	return web.RedirectRoute("dashboard")
}

func expired() *web.Response {
	return web.Fail(&web.Error{Status: http.StatusNotFound, Message: "This invitation is invalid or has expired."})
}
