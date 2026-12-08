package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type tokenContextKey struct{}

type TokenAuth struct {
	RequireAdmin bool
}

func (m TokenAuth) Handle(r *web.Request, next web.Next) *web.Response {
	raw := ExtractBearerToken(r.Request)
	if raw == "" {
		return web.Abort(http.StatusUnauthorized)
	}

	token, err := AuthenticateToken(r, raw)
	if err != nil {
		var notFound *db.NotFoundError
		if errors.As(err, &notFound) {
			return web.Abort(http.StatusUnauthorized)
		}

		return web.Fail(err)
	}

	if m.RequireAdmin && token.Scope != models.TokenScopeAdmin {
		return web.Abort(http.StatusForbidden)
	}

	ctx := context.WithValue(r.Context(), tokenContextKey{}, token)

	return next(r.WithContext(ctx))
}

func ExtractBearerToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		if strings.HasPrefix(auth, "Bearer ") {
			return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
		if strings.HasPrefix(auth, "bearer ") {
			return strings.TrimSpace(strings.TrimPrefix(auth, "bearer "))
		}
	}

	return strings.TrimSpace(r.URL.Query().Get("token"))
}

func AuthenticateToken(ctx context.Context, raw string) (models.APIToken, error) {
	hash := actions.HashToken(raw)
	token, err := model.Query[models.APIToken]().
		WhereEq("token_hash", hash).
		First(ctx)
	if err != nil {
		return models.APIToken{}, err
	}

	now := date.Now(ctx)
	_ = model.Update(ctx, &token, db.Values{"last_used_at": &now})
	token.LastUsedAt = &now

	return token, nil
}

func TokenFromContext(ctx context.Context) (models.APIToken, bool) {
	token, ok := ctx.Value(tokenContextKey{}).(models.APIToken)

	return token, ok
}
