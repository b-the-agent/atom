// Package oauthtokens trades an approved authorization code for an API token
// (RFC 6749 section 4.1.3, with PKCE), and a refresh token for a new one
// (section 6).
package oauthtokens

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/actions"
)

type TokenRequest struct {
	GrantType    string `json:"grant_type"`
	Code         string `json:"code"`
	RedirectURI  string `json:"redirect_uri"`
	ClientID     string `json:"client_id"`
	CodeVerifier string `json:"code_verifier"`
	RefreshToken string `json:"refresh_token"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[TokenRequest]()
	if err != nil {
		return refuse("invalid_request", "Send the token request as a form.")
	}

	var grant actions.OAuthGrant
	switch form.GrantType {
	case "authorization_code":
		grant, err = actions.RedeemOAuthCode(r, form.ClientID, form.Code, form.RedirectURI, form.CodeVerifier)
	case "refresh_token":
		grant, err = actions.RefreshOAuthToken(r, form.ClientID, form.RefreshToken)
	default:
		return refuse("unsupported_grant_type", "Atom issues tokens for authorization codes and refresh tokens only.")
	}
	if errors.Is(err, actions.ErrOAuthGrantInvalid) || errors.Is(err, actions.ErrOAuthRefreshInvalid) {
		return refuse("invalid_grant", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}

	body := map[string]any{
		"access_token":  grant.AccessToken,
		"token_type":    "Bearer",
		"expires_in":    grant.ExpiresIn,
		"refresh_token": grant.RefreshToken,
	}
	if len(grant.Permissions) > 0 {
		body["scope"] = strings.Join(grant.Permissions, " ")
	}
	res := web.JSON(body)
	res.Header.Set("Cache-Control", "no-store")

	return res
}

func refuse(code, description string) *web.Response {
	return web.JSON(map[string]string{"error": code, "error_description": description}).WithStatus(http.StatusBadRequest)
}
