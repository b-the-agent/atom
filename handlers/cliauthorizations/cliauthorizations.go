package cliauthorizations

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
)

type Approval struct {
	Code string `json:"code"`
}

func (f *Approval) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Code, rule.Required, rule.Max(20)),
	)
}

func Create(r *web.Request) *web.Response {
	caller := middleware.CallerFrom(r)
	props := inertia.Props{
		"code":      r.URL.Query().Get("code"),
		"canManage": caller.Can(middleware.Manage),
		"login":     nil,
	}

	// Naming the machine that asked lets the member spot a link someone else sent them.
	if code := r.URL.Query().Get("code"); code != "" {
		login, err := actions.FindCLILogin(r, code)
		if err == nil {
			props["login"] = map[string]any{"name": login.Name, "created_at": login.CreatedAt}
		} else if !errors.Is(err, actions.ErrCLILoginInvalid) {
			return web.Fail(err)
		}
	}

	return inertia.Render("auth/AuthorizeCli", props)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Approval]()
	if err != nil {
		return web.Fail(err)
	}

	caller := middleware.CallerFrom(r)

	login, err := actions.ApproveCLILogin(r, form.Code, caller.Team.ID, caller.User.ID)
	if errors.Is(err, actions.ErrCLILoginInvalid) {
		return web.Invalid("code", "This code is invalid or has expired. Run atom login again.")
	}
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "The Atom CLI on "+login.Name+" is signed in to "+caller.Team.Name+". Return to your terminal.")

	return web.RedirectRoute("dashboard")
}
