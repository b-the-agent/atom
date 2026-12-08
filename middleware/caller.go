package middleware

import (
	"context"
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
)

type Ability int

const (
	// Connect covers what a device needs: the socket, events, and firmware downloads.
	Connect Ability = iota
	// Operate covers managing devices, releases, and deployments.
	Operate
	// Manage covers API tokens, members, and invitations.
	Manage
)

// Caller is who a request acts as: a signed-in team member or an API token.
type Caller struct {
	Team      models.Team
	User      *models.User
	Role      string
	Token     *models.APIToken
	SessionID string
}

func (c Caller) Can(ability Ability) bool {
	return c.reach() >= ability
}

func (c Caller) reach() Ability {
	if c.Token != nil {
		switch c.Token.Scope {
		case models.TokenScopeAdmin:
			return Manage
		case models.TokenScopeFleet:
			return Operate
		default:
			return Connect
		}
	}

	if c.Role == models.RoleOwner || c.Role == models.RoleAdmin {
		return Manage
	}

	return Operate
}

func (c Caller) Name() string {
	if c.Token != nil {
		return c.Token.Name
	}

	return c.User.Name
}

// Grantor is the member answerable for what the caller creates: the user, or
// whoever issued the token being used.
func (c Caller) Grantor() *int64 {
	if c.Token != nil {
		return c.Token.CreatedBy
	}

	return &c.User.ID
}

// StillAuthorized reports whether the caller's token, membership, and session
// still exist, so a long-lived stream can end when access is revoked.
func (c Caller) StillAuthorized(ctx context.Context) bool {
	if c.Token != nil {
		exists, err := model.Query[models.APIToken]().WhereEq("id", c.Token.ID).Exists(ctx)

		return exists && err == nil
	}

	if services.From(ctx).SignedOut.Has(c.SessionID) {
		return false
	}

	exists, err := Scoped[models.TeamMember](ctx).WhereEq("user_id", c.User.ID).Exists(ctx)

	return exists && err == nil
}

type callerContextKey struct{}

func withCaller(r *web.Request, caller Caller) *web.Request {
	return r.WithContext(context.WithValue(r.Context(), callerContextKey{}, caller))
}

func CallerFrom(ctx context.Context) Caller {
	caller, ok := ctx.Value(callerContextKey{}).(Caller)
	if !ok {
		panic("middleware: ctx has no caller: put the route behind middleware.Authenticate or middleware.ResolveTeam")
	}

	return caller
}

// Scoped starts a query that only sees the caller's team's rows.
func Scoped[T any](ctx context.Context) *model.Builder[T] {
	return model.Query[T]().WhereEq("team_id", CallerFrom(ctx).Team.ID)
}

// Require rejects callers whose role or token scope doesn't reach Ability.
type Require struct {
	Ability Ability
}

func (m Require) Handle(r *web.Request, next web.Next) *web.Response {
	if !CallerFrom(r).Can(m.Ability) {
		return web.Abort(http.StatusForbidden)
	}

	return next(r)
}
