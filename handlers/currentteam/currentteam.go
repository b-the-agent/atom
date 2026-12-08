package currentteam

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type SwitchTeam struct {
	TeamID int64 `json:"team_id"`
}

func (f *SwitchTeam) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.TeamID, rule.Required))
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[SwitchTeam]()
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if _, err := actions.FindMembership(r, user.ID, form.TeamID); err != nil {
		return web.Fail(err)
	}

	if err := actions.SwitchTeam(r, user, form.TeamID); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("dashboard")
}
