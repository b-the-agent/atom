package dashboards

import (
	"fmt"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

const slugPattern = `^[a-z0-9][a-z0-9-]{1,62}$`

type StoreDashboard struct {
	Name        string         `json:"name"`
	Spec        map[string]any `json:"spec"`
	Slug        *string        `json:"slug"`
	Public      bool           `json:"public"`
	Interactive bool           `json:"interactive"`
}

func (f *StoreDashboard) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Slug, rule.Regex(slugPattern)),
	)
}

// UpdateDashboard changes only the fields sent. Patch is an RFC 6902 JSON
// Patch applied to the stored spec, so an agent can send one small edit
// instead of the whole spec. Version, when sent, must match the stored one,
// so the editor, MCP agents and the console's agent can't overwrite each
// other's edits unseen.
type UpdateDashboard struct {
	Name        validation.Sometimes[string]            `json:"name"`
	Spec        validation.Sometimes[map[string]any]    `json:"spec"`
	Patch       validation.Sometimes[[]actions.PatchOp] `json:"patch"`
	Version     validation.Sometimes[int]               `json:"version"`
	Slug        validation.Sometimes[*string]           `json:"slug"`
	Public      validation.Sometimes[bool]              `json:"public"`
	Interactive validation.Sometimes[bool]              `json:"interactive"`
}

func (f *UpdateDashboard) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Slug, rule.Regex(slugPattern)),
	)
}

func Index(r *web.Request) *web.Response {
	items, err := middleware.Scoped[models.Dashboard](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"dashboards": items})
}

func Store(r *web.Request) *web.Response {
	// A fleet token sees only its fleet's devices, and dashboards belong to the whole team.
	if middleware.CallerFrom(r).Fleet != "" {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Validate[StoreDashboard]()
	if err != nil {
		return web.Fail(err)
	}
	if (form.Public || form.Interactive) && !middleware.CallerFrom(r).Can(middleware.Manage) {
		return web.Abortf(http.StatusForbidden, "only owners and admins can publish dashboards")
	}
	if denied := publishDenied(r, form.Public, form.Interactive); denied != nil {
		return denied
	}
	spec := cleanSpec(form.Spec)
	form.Slug = noBlank(form.Slug)
	if invalid := check(r, 0, spec, form.Slug, form.Public); invalid != nil {
		return web.InvalidErrors(invalid)
	}

	dashboard := models.Dashboard{
		TeamID:      middleware.CallerFrom(r).Team.ID,
		Name:        form.Name,
		Spec:        db.NewJSON(spec),
		Version:     1,
		Slug:        form.Slug,
		Public:      form.Public,
		Interactive: form.Interactive,
	}
	if err := model.Create(r, &dashboard); err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{"dashboard": dashboard})
}

func Show(r *web.Request) *web.Response {
	dashboard, err := middleware.Scoped[models.Dashboard](r).FromRoute(r, "dashboard")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"dashboard": dashboard})
}

func Update(r *web.Request) *web.Response {
	dashboard, err := middleware.Scoped[models.Dashboard](r).FromRoute(r, "dashboard")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[UpdateDashboard]()
	if err != nil {
		return web.Fail(err)
	}

	if form.Version.Present && form.Version.Value != dashboard.Version {
		return web.Abortf(http.StatusConflict, "the dashboard changed since version %d; it is at version %d", form.Version.Value, dashboard.Version)
	}
	// A published page's spec decides what visitors reach, so changing it is publishing too.
	publishing := form.Public.Present || form.Interactive.Present ||
		(dashboard.Public && (form.Spec.Present || form.Patch.Present || form.Slug.Present))
	if publishing && !middleware.CallerFrom(r).Can(middleware.Manage) {
		return web.Abortf(http.StatusForbidden, "only owners and admins can publish dashboards or change published ones")
	}
	if publishing {
		public := dashboard.Public || (form.Public.Present && form.Public.Value)
		interactive := dashboard.Interactive || (form.Interactive.Present && form.Interactive.Value)
		if denied := publishDenied(r, public, interactive); denied != nil {
			return denied
		}
	}

	spec := dashboard.Spec.V
	switch {
	case form.Spec.Present && form.Patch.Present:
		var invalid validation.Errors
		invalid.Add("patch", "Send either spec or patch, not both.")
		return web.InvalidErrors(invalid)
	case form.Spec.Present:
		spec = form.Spec.Value
	case form.Patch.Present:
		patched, err := actions.ApplyPatch(spec, form.Patch.Value)
		if err != nil {
			var invalid validation.Errors
			invalid.Add("patch", err.Error())
			return web.InvalidErrors(invalid)
		}
		spec = patched
	}
	spec = cleanSpec(spec)

	slug := dashboard.Slug
	if form.Slug.Present {
		slug = noBlank(form.Slug.Value)
	}
	public := dashboard.Public
	if form.Public.Present {
		public = form.Public.Value
	}
	if invalid := check(r, dashboard.ID, spec, slug, public); invalid != nil {
		return web.InvalidErrors(invalid)
	}

	values := db.Values{
		"spec_json": db.NewJSON(spec),
		"slug":      slug,
		"public":    public,
		"version":   dashboard.Version + 1,
	}
	if form.Name.Present {
		values["name"] = form.Name.Value
	}
	if form.Interactive.Present {
		values["interactive"] = form.Interactive.Value
	}
	// The version in the WHERE makes the check and the write one step, so of
	// two saves from the same version only the first lands.
	updated, err := model.Query[models.Dashboard]().
		WhereEq("id", dashboard.ID).
		WhereEq("version", dashboard.Version).
		Update(r, values)
	if err != nil {
		return web.Fail(err)
	}
	if updated == 0 {
		return web.Abortf(http.StatusConflict, "the dashboard changed while saving; read it again")
	}
	dashboard, err = model.Query[models.Dashboard]().Find(r, dashboard.ID)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"dashboard": dashboard})
}

func Destroy(r *web.Request) *web.Response {
	dashboard, err := middleware.Scoped[models.Dashboard](r).FromRoute(r, "dashboard")
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &dashboard); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// noBlank treats an empty slug as none, so it never collides in the unique index.
func noBlank(slug *string) *string {
	if slug == nil || *slug == "" {
		return nil
	}
	return slug
}

// cleanSpec drops seeded device state, which the page fills from the device
// itself, so a spec can't show made-up readings.
func cleanSpec(spec map[string]any) map[string]any {
	if spec == nil {
		return map[string]any{}
	}
	if state, ok := spec["state"].(map[string]any); ok {
		delete(state, "devices")
	}
	return spec
}

// check rejects a malformed spec, one that reaches another team's device or
// binds a device action unsafely, a taken slug, and publishing without one.
func check(r *web.Request, id int64, spec map[string]any, slug *string, public bool) validation.Errors {
	var invalid validation.Errors
	for _, problem := range actions.CheckDashboardSpec(spec) {
		invalid.Add("spec", problem)
	}

	refs, problems := actions.DashboardReferences(spec)
	for _, problem := range problems {
		invalid.Add("spec", problem)
	}
	if len(refs) > 0 {
		ids := slices.Collect(maps.Keys(refs))
		owned, err := middleware.Scoped[models.Device](r).WhereIn("id", ids).Count(r)
		if err != nil || int(owned) != len(ids) {
			invalid.Add("spec", "The spec names a device that does not exist.")
		}
	}

	if public && (slug == nil || *slug == "") {
		invalid.Add("slug", "Publishing a dashboard needs a slug for its address.")
	}
	if slug != nil && *slug != "" {
		taken, err := model.Query[models.Dashboard]().WhereEq("slug", *slug).WhereNe("id", id).Exists(r)
		if err != nil || taken {
			invalid.Add("slug", fmt.Sprintf("The address /d/%s is taken.", *slug))
		}
	}

	if len(invalid) == 0 {
		return nil
	}
	return invalid
}

// publishDenied stops an app from opening devices to visitors beyond what its
// own token may do: a public page shows device values, and an interactive one
// controls devices.
func publishDenied(r *web.Request, public, interactive bool) *web.Response {
	caller := middleware.CallerFrom(r)
	if public && !caller.Allows(models.PermissionDevicesRead) {
		return web.Abortf(http.StatusForbidden, "publishing a dashboard needs the devices:read permission")
	}
	if interactive && !caller.Allows(models.PermissionDevicesControl) {
		return web.Abortf(http.StatusForbidden, "an interactive dashboard needs the devices:control permission")
	}

	return nil
}
