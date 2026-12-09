package uiviews

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
	"app/uipreview"
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,48}$`)

// UpdateView creates or replaces the view named in the route.
type UpdateView struct {
	Spec        any    `json:"spec"`
	Description string `json:"description"`
}

func Index(r *web.Request) *web.Response {
	views, err := middleware.Scoped[models.UIView](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"views": views})
}

func Show(r *web.Request) *web.Response {
	view, err := middleware.Scoped[models.UIView](r).WhereEq("name", r.PathValue("view")).First(r)
	if err != nil {
		return web.Abortf(http.StatusNotFound, "no UI view named %q", r.PathValue("view"))
	}

	return web.JSON(map[string]any{"view": view})
}

func Update(r *web.Request) *web.Response {
	if middleware.CallerFrom(r).Fleet != "" {
		return web.Abortf(http.StatusForbidden, "UI views are shared by the whole team, so a fleet token cannot change them.")
	}
	name := r.PathValue("view")
	form, err := r.Bind[UpdateView]()
	if err != nil {
		return web.Fail(err)
	}
	var invalid validation.Errors
	if !namePattern.MatchString(name) {
		invalid.Add("name", "A view name is 1 to 48 letters, digits, _ . or -.")
	}
	spec, _ := json.Marshal(form.Spec)
	errs, warnings := uipreview.CheckSpec(spec)
	for _, e := range errs {
		invalid.Add("spec", e)
	}
	if len(form.Description) > 500 {
		invalid.Add("description", "The description is at most 500 characters.")
	}
	if len(invalid) > 0 {
		return web.InvalidErrors(invalid)
	}

	caller := middleware.CallerFrom(r)
	view, err := middleware.Scoped[models.UIView](r).WhereEq("name", name).First(r)
	var notFound *db.NotFoundError
	switch {
	case errors.As(err, &notFound):
		view = models.UIView{TeamID: caller.Team.ID, Name: name, Description: form.Description, Spec: db.NewJSON(json.RawMessage(spec))}
		err = model.Create(r, &view)
	case err == nil:
		err = model.Update(r, &view, db.Values{"spec_json": db.NewJSON(json.RawMessage(spec)), "description": form.Description})
	}
	if err != nil {
		return web.Fail(err)
	}
	actions.PushView(r, caller.Team.ID, name)
	if warnings == nil {
		warnings = []string{}
	}

	return web.JSON(map[string]any{"view": view, "warnings": warnings})
}

func Destroy(r *web.Request) *web.Response {
	view, err := middleware.Scoped[models.UIView](r).WhereEq("name", r.PathValue("view")).First(r)
	if err != nil {
		return web.Abortf(http.StatusNotFound, "no UI view named %q", r.PathValue("view"))
	}
	if err := model.Delete(r, &view); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
