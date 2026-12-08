package clilogins

import (
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
)

type StoreLogin struct {
	Name string `json:"name"`
}

func (f *StoreLogin) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
	)
}

// Store starts an `atom login`. Anyone may start one; only a signed-in member
// approving its code in the browser turns it into a token.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreLogin]()
	if err != nil {
		return web.Fail(err)
	}

	login, secret, err := actions.StartCLILogin(r, form.Name)
	if err != nil {
		return web.Fail(err)
	}

	page, err := urls.Route(r, "cli-login")
	if err != nil {
		return web.Fail(err)
	}
	pageWithCode, err := urls.Route(r, "cli-login", "code", login.Code)
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{
		"code":                      login.Code,
		"secret":                    secret,
		"verification_uri":          page,
		"verification_uri_complete": pageWithCode,
		"expires_at":                login.ExpiresAt,
		"interval":                  2,
	})
}
