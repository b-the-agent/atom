package middleware

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

const rememberCookie = "remember_web"

// Authenticate identifies an API request's caller. Devices, the CLI, and the
// SDK send a bearer token; the dashboard sends the session cookie it signed
// in with, which Session (the web group's session middleware) reads.
type Authenticate struct {
	Session web.Stack
}

func (m Authenticate) Handle(r *web.Request, next web.Next) *web.Response {
	if raw := bearerToken(r.Request); raw != "" {
		return viaToken(r, raw, next)
	}

	if !m.hasSession(r) {
		return web.Abort(http.StatusUnauthorized)
	}

	handle := web.Next(func(r *web.Request) *web.Response {
		return viaUser(r, func(r *web.Request) *web.Response {
			return rejectStalePage(r, next)
		})
	})
	for _, layer := range slices.Backward(m.Session) {
		inner := handle
		handle = func(r *web.Request) *web.Response {
			return layer.Handle(r, inner)
		}
	}

	return handle(r)
}

// hasSession keeps anonymous API requests from each starting a session.
func (m Authenticate) hasSession(r *web.Request) bool {
	if auth.ID(r) != "" {
		return true
	}

	for _, name := range []string{config.From(r).Session.Cookie, rememberCookie} {
		if _, err := r.Cookie(name); err == nil {
			return true
		}
	}

	return false
}

// ResolveTeam identifies the team a signed-in user works in on web routes.
type ResolveTeam struct{}

func (ResolveTeam) Handle(r *web.Request, next web.Next) *web.Response {
	return viaUser(r, func(r *web.Request) *web.Response {
		caller := CallerFrom(r)

		memberships, err := actions.Memberships(r, caller.User.ID)
		if err != nil {
			return web.Fail(err)
		}

		inertia.Share(r, "auth.team", caller.Team)
		inertia.Share(r, "auth.role", caller.Role)
		inertia.Share(r, "auth.memberships", memberships)

		// A redirect after switching teams repeats the old page's headers, so only writes are checked...
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			return next(r)
		}

		return rejectStalePage(r, next)
	})
}

func viaUser(r *web.Request, next web.Next) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Fail(auth.ErrUnauthenticated)
	}

	member, err := actions.CurrentMembership(r, user)
	if errors.Is(err, actions.ErrNoTeam) {
		return web.Fail(&web.Error{Status: http.StatusForbidden, Message: "You don't belong to a team."})
	}
	if err != nil {
		return web.Fail(err)
	}

	return next(withCaller(r, Caller{Team: *member.Team, User: user, Role: member.Role, SessionID: r.Session().ID()}))
}

// rejectStalePage refuses a page rendered for one team once the user has
// switched to another in a different tab, so its requests can't land there.
func rejectStalePage(r *web.Request, next web.Next) *web.Response {
	shown := cmp.Or(r.Header.Get("X-Team-ID"), r.URL.Query().Get("team_id"))
	if shown != "" && shown != strconv.FormatInt(CallerFrom(r).Team.ID, 10) {
		return web.Fail(&web.Error{
			Status:  http.StatusConflict,
			Message: "You switched teams in another tab. Reload this page to continue.",
		})
	}

	return next(r)
}

func viaToken(r *web.Request, raw string, next web.Next) *web.Response {
	caller, err := TokenCaller(r, raw)
	if db.IsNotFound(err) || errors.Is(err, ErrTokenExpired) {
		return web.Abort(http.StatusUnauthorized)
	}
	if errors.Is(err, ErrNotApproved) {
		return web.Abortf(http.StatusForbidden, "%s", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}

	return next(withCaller(r, caller))
}

// TokenCaller is the caller a raw API token acts as. A gateway socket uses it
// for each device it relays, since those devices never make a request of
// their own.
func TokenCaller(ctx context.Context, raw string) (Caller, error) {
	token, err := findToken(ctx, raw)
	if err != nil {
		return Caller{}, err
	}

	team, err := model.Find[models.Team](ctx, token.TeamID)
	if err != nil {
		return Caller{}, err
	}

	if token.DeviceID != nil {
		if err := checkApproval(ctx, *token.DeviceID); err != nil {
			return Caller{}, err
		}
	}

	caller := Caller{Team: team, Token: &token}
	if token.FleetID != nil {
		fleet, err := model.Query[models.Fleet]().WhereEq("team_id", team.ID).Find(ctx, *token.FleetID)
		if err != nil {
			return Caller{}, err
		}
		caller.Fleet = fleet.Name
	}

	return caller, nil
}

// ErrTokenExpired refuses an OAuth access token past its expiry; the app
// gets a new one with its refresh token.
var ErrTokenExpired = errors.New("token expired")

func findToken(ctx context.Context, raw string) (models.APIToken, error) {
	token, err := model.Query[models.APIToken]().
		WhereEq("token_hash", actions.HashToken(raw)).
		First(ctx)
	if err != nil {
		return models.APIToken{}, err
	}
	token.Hydrate()

	now := date.Now(ctx)
	if token.Expired(now) {
		return models.APIToken{}, ErrTokenExpired
	}
	_ = model.Update(ctx, &token, db.Values{"last_used_at": &now})
	token.LastUsedAt = &now

	return token, nil
}

func bearerToken(r *http.Request) string {
	if scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " "); ok && strings.EqualFold(scheme, "Bearer") {
		return strings.TrimSpace(token)
	}

	return strings.TrimSpace(r.URL.Query().Get("token"))
}

// ErrNotApproved refuses a device that provisioned itself until someone
// approves it out of quarantine, or after someone denied it.
var ErrNotApproved = errors.New("device is not approved")

func checkApproval(ctx context.Context, deviceID int64) error {
	device, err := model.Find[models.Device](ctx, deviceID)
	if err != nil {
		return err
	}
	switch device.Approval {
	case models.ApprovalQuarantined:
		return fmt.Errorf("%w: it is quarantined until someone approves it in fleet %s", ErrNotApproved, device.Fleet)
	case models.ApprovalDenied:
		return fmt.Errorf("%w: it was denied", ErrNotApproved)
	}

	return nil
}
