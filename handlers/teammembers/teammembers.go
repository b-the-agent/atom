package teammembers

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type ChangeRole struct {
	Role string `json:"role"`
}

func (f *ChangeRole) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Role, rule.Required, rule.In(models.RoleAdmin, models.RoleMember)),
	)
}

func Update(r *web.Request) *web.Response {
	member, err := middleware.Scoped[models.TeamMember](r).FromRoute(r, "member")
	if err != nil {
		return web.Fail(err)
	}
	if member.Role == models.RoleOwner {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[ChangeRole]()
	if err != nil {
		return web.Fail(err)
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		if form.Role == models.RoleMember {
			if err := actions.RevokeGrants(ctx, member.TeamID, member.UserID); err != nil {
				return err
			}
		}

		return model.Update(ctx, &member, db.Values{"role": form.Role})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.Back()
}

// Destroy removes a member, or lets a member leave. Owners stay, so a team always has one.
func Destroy(r *web.Request) *web.Response {
	member, err := middleware.Scoped[models.TeamMember](r).FromRoute(r, "member")
	if err != nil {
		return web.Fail(err)
	}

	caller := middleware.CallerFrom(r)
	leaving := member.UserID == caller.User.ID
	if member.Role == models.RoleOwner || !leaving && !caller.Can(middleware.Manage) {
		return web.Abort(http.StatusForbidden)
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		if err := actions.RevokeGrants(ctx, member.TeamID, member.UserID); err != nil {
			return err
		}

		return model.Delete(ctx, &member)
	})
	if err != nil {
		return web.Fail(err)
	}

	if leaving {
		return web.RedirectRoute("dashboard")
	}

	return web.Back()
}
