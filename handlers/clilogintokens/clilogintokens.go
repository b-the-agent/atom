package clilogintokens

import (
	"errors"
	"net/http"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
)

type StoreToken struct {
	Secret string `json:"secret"`
}

func (f *StoreToken) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Secret, rule.Required),
	)
}

// Store is what the terminal polls: 202 until a member approves the code,
// then the API token, once.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreToken]()
	if err != nil {
		return web.Fail(err)
	}

	plaintext, team, err := actions.RedeemCLILogin(r, form.Secret)
	if errors.Is(err, actions.ErrCLILoginPending) {
		return web.JSON(map[string]string{"status": "pending"}).WithStatus(http.StatusAccepted)
	}
	if errors.Is(err, actions.ErrCLILoginInvalid) {
		return web.Fail(&web.Error{Status: http.StatusGone, Message: "This sign-in expired. Run atom login again."})
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{
		"token": plaintext,
		"team":  team,
	})
}
