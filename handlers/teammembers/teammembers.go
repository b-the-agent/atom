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

func Index(r *web.Request) *web.Response {
	members, err := middleware.Scoped[models.TeamMember](r).With("user").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"members": members})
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

	if r.ExpectsJSON() {
		return web.JSON(map[string]any{"member": member})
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
	leaving := caller.User != nil && member.UserID == caller.User.ID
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

	if r.ExpectsJSON() {
		return web.NoContent()
	}
	if leaving {
		return web.RedirectRoute("dashboard")
	}

	return web.Back()
}
