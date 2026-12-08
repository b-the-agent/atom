// Package oauthtokens trades an approved authorization code for an API token
// (RFC 6749 section 4.1.3, with PKCE).
package oauthtokens

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/actions"
)

type TokenRequest struct {
	GrantType    string `json:"grant_type"`
	Code         string `json:"code"`
	RedirectURI  string `json:"redirect_uri"`
	ClientID     string `json:"client_id"`
	CodeVerifier string `json:"code_verifier"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[TokenRequest]()
	if err != nil {
		return refuse("invalid_request", "Send the token request as a form.")
	}
	if form.GrantType != "authorization_code" {
		return refuse("unsupported_grant_type", "Atom issues tokens for authorization codes only.")
	}

	token, err := actions.RedeemOAuthCode(r, form.ClientID, form.Code, form.RedirectURI, form.CodeVerifier)
	if errors.Is(err, actions.ErrOAuthGrantInvalid) {
		return refuse("invalid_grant", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}

	res := web.JSON(map[string]string{"access_token": token, "token_type": "Bearer"})
	res.Header.Set("Cache-Control", "no-store")

	return res
}

func refuse(code, description string) *web.Response {
	return web.JSON(map[string]string{"error": code, "error_description": description}).WithStatus(http.StatusBadRequest)
}
