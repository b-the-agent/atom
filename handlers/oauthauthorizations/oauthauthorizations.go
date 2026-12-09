// Package oauthauthorizations asks a signed-in member whether an MCP client
// may act on their team, and sends the client back with a code or a refusal.
package oauthauthorizations

import (
	"net/http"
	"net/url"
	"slices"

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
	// Scope lists the permissions the app asks for; empty asks for the member's full reach.
	Scope string `json:"scope"`
	// Fleet confines the app to one fleet, chosen by the member on the consent page.
	Fleet   string `json:"fleet"`
	Approve bool   `json:"approve"`
}

func Create(r *web.Request) *web.Response {
	request, err := r.Query[Authorization]()
	if err != nil {
		return web.Fail(err)
	}

	client, permissions, refusal := check(r, request)
	if refusal != nil {
		return refusal
	}

	fleets, err := middleware.Scoped[models.Fleet](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	fleetNames := make([]string, len(fleets))
	for i, f := range fleets {
		fleetNames[i] = f.Name
	}

	asked := make([]models.Permission, 0, len(permissions))
	for _, p := range models.Permissions {
		if slices.Contains(permissions, p.Name) {
			asked = append(asked, p)
		}
	}

	redirect, _ := url.Parse(request.RedirectURI)

	return inertia.Render("auth/AuthorizeApp", inertia.Props{
		"client":      map[string]string{"name": client.Name, "redirect": redirect.Scheme + "://" + redirect.Host},
		"request":     request,
		"canManage":   middleware.CallerFrom(r).Can(middleware.Manage),
		"permissions": asked,
		"fleets":      fleetNames,
	})
}

func Store(r *web.Request) *web.Response {
	request, err := r.Bind[Authorization]()
	if err != nil {
		return web.Fail(err)
	}

	client, permissions, refusal := check(r, request)
	if refusal != nil {
		return refusal
	}
	if !request.Approve {
		return back(request, url.Values{"error": {"access_denied"}})
	}

	var fleetID *int64
	if request.Fleet != "" {
		fleet, err := middleware.Scoped[models.Fleet](r).WhereEq("name", request.Fleet).First(r)
		if db.IsNotFound(err) {
			return web.Abortf(http.StatusUnprocessableEntity, "No fleet is named %s.", request.Fleet)
		}
		if err != nil {
			return web.Fail(err)
		}
		fleetID = &fleet.ID
	}

	caller := middleware.CallerFrom(r)
	code, err := actions.IssueOAuthCode(r, client, caller.Team.ID, caller.User.ID, request.RedirectURI, request.CodeChallenge, permissions, fleetID)
	if err != nil {
		return web.Fail(err)
	}

	return back(request, url.Values{"code": {code}})
}

// check refuses a malformed request on this page rather than sending it back
// to the client, so only a member's click ever leaves Atom for a redirect URI
// and nobody can use this page to bounce people to a site of their choosing.
func check(r *web.Request, request Authorization) (models.OAuthClient, []string, *web.Response) {
	client, err := actions.FindOAuthClient(r, request.ClientID)
	if db.IsNotFound(err) {
		return client, nil, web.Abortf(http.StatusBadRequest, "This app is not registered with Atom. Connect it again.")
	}
	if err != nil {
		return client, nil, web.Fail(err)
	}
	if !client.Redirects(request.RedirectURI) {
		return client, nil, web.Abortf(http.StatusBadRequest, "This app asked to return somewhere it did not register. Connect it again.")
	}

	if request.ResponseType != "code" || request.CodeChallenge == "" || request.CodeChallengeMethod != "S256" {
		return client, nil, web.Abortf(http.StatusBadRequest, "This app asked to sign in in a way Atom does not support. Atom needs PKCE with S256.")
	}

	permissions, err := actions.ParsePermissions(request.Scope)
	if err != nil {
		return client, nil, web.Abortf(http.StatusBadRequest, "This app asked for a permission Atom does not have (%s). Connect it again.", err.Error())
	}

	return client, permissions, nil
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
