package teams

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type TeamName struct {
	Name string `json:"name"`
}

func (f *TeamName) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Name, rule.Required, rule.Max(80)))
}

func Store(r *web.Request) *web.Response {
	form, err := r.ValidateIn[TeamName]("createTeam")
	if err != nil {
		return web.Fail(err)
	}

	team, err := actions.CreateTeam(r, models.CurrentUser(r), form.Name)
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Created "+team.Name+".")

	return web.RedirectRoute("dashboard")
}

func Show(r *web.Request) *web.Response {
	return web.JSON(map[string]any{"team": middleware.CallerFrom(r).Team})
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[TeamName]()
	if err != nil {
		return web.Fail(err)
	}

	team := middleware.CallerFrom(r).Team
	if err := model.Update(r, &team, db.Values{"name": form.Name}); err != nil {
		return web.Fail(err)
	}

	if r.ExpectsJSON() {
		return web.JSON(map[string]any{"team": team})
	}

	inertia.Flash(r, "status", "Team renamed.")

	return web.Back()
}
