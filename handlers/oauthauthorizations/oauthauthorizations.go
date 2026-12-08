// Package oauthauthorizations asks a signed-in member whether an MCP client
// may act on their team, and sends the client back with a code or a refusal.
package oauthauthorizations

import (
	"net/http"
	"net/url"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type Authorization struct {
	ResponseType        string `json:"response_type"`
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	State               string `json:"state"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
	Approve             bool   `json:"approve"`
}

func Create(r *web.Request) *web.Response {
	request, err := r.Query[Authorization]()
	if err != nil {
		return web.Fail(err)
	}

	client, refusal := check(r, request)
	if refusal != nil {
		return refusal
	}

	redirect, _ := url.Parse(request.RedirectURI)

	return inertia.Render("auth/AuthorizeApp", inertia.Props{
		"client":    map[string]string{"name": client.Name, "redirect": redirect.Scheme + "://" + redirect.Host},
		"request":   request,
		"canManage": middleware.CallerFrom(r).Can(middleware.Manage),
	})
}

func Store(r *web.Request) *web.Response {
	request, err := r.Bind[Authorization]()
	if err != nil {
		return web.Fail(err)
	}

	client, refusal := check(r, request)
	if refusal != nil {
		return refusal
	}
	if !request.Approve {
		return back(request, url.Values{"error": {"access_denied"}})
	}

	caller := middleware.CallerFrom(r)
	code, err := actions.IssueOAuthCode(r, client, caller.Team.ID, caller.User.ID, request.RedirectURI, request.CodeChallenge)
	if err != nil {
		return web.Fail(err)
	}

	return back(request, url.Values{"code": {code}})
}

// check refuses a malformed request on this page rather than sending it back
// to the client, so only a member's click ever leaves Atom for a redirect URI
// and nobody can use this page to bounce people to a site of their choosing.
func check(r *web.Request, request Authorization) (models.OAuthClient, *web.Response) {
	client, err := actions.FindOAuthClient(r, request.ClientID)
	if db.IsNotFound(err) {
		return client, web.Abortf(http.StatusBadRequest, "This app is not registered with Atom. Connect it again.")
	}
	if err != nil {
		return client, web.Fail(err)
	}
	if !client.Redirects(request.RedirectURI) {
		return client, web.Abortf(http.StatusBadRequest, "This app asked to return somewhere it did not register. Connect it again.")
	}

	if request.ResponseType != "code" || request.CodeChallenge == "" || request.CodeChallengeMethod != "S256" {
		return client, web.Abortf(http.StatusBadRequest, "This app asked to sign in in a way Atom does not support. Atom needs PKCE with S256.")
	}

	return client, nil
}

func back(request Authorization, params url.Values) *web.Response {
	redirect, _ := url.Parse(request.RedirectURI)
	query := redirect.Query()
	for k, v := range params {
		query[k] = v
	}
	if request.State != "" {
		query.Set("state", request.State)
	}
	redirect.RawQuery = query.Encode()

	return inertia.Location(redirect.String())
}
