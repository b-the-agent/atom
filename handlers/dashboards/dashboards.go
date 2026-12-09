package dashboards

import (
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

const maxWidgets = 100

type StoreDashboard struct {
	Name    string                   `json:"name"`
	Widgets []models.DashboardWidget `json:"widgets"`
}

func (f *StoreDashboard) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
	)
}

type UpdateDashboard struct {
	Name    validation.Sometimes[string]                   `json:"name"`
	Widgets validation.Sometimes[[]models.DashboardWidget] `json:"widgets"`
}

func (f *UpdateDashboard) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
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
	form, err := r.Validate[StoreDashboard]()
	if err != nil {
		return web.Fail(err)
	}
	widgets := form.Widgets
	if widgets == nil {
		widgets = []models.DashboardWidget{}
	}
	if invalid := checkWidgets(r, widgets); invalid != nil {
		return web.InvalidErrors(invalid)
	}

	dashboard := models.Dashboard{
		TeamID:  middleware.CallerFrom(r).Team.ID,
		Name:    form.Name,
		Widgets: db.NewJSON(widgets),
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

	values := db.Values{}
	if form.Name.Present {
		values["name"] = form.Name.Value
	}
	if form.Widgets.Present {
		widgets := form.Widgets.Value
		if widgets == nil {
			widgets = []models.DashboardWidget{}
		}
		if invalid := checkWidgets(r, widgets); invalid != nil {
			return web.InvalidErrors(invalid)
		}
		values["widgets_json"] = db.NewJSON(widgets)
	}
	if len(values) > 0 {
		if err := model.Update(r, &dashboard, values); err != nil {
			return web.Fail(err)
		}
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

// checkWidgets rejects widgets that name another team's device. Components
// are not checked against the device, which may not have said hello yet.
func checkWidgets(r *web.Request, widgets []models.DashboardWidget) validation.Errors {
	var invalid validation.Errors
	if len(widgets) > maxWidgets {
		invalid.Add("widgets", fmt.Sprintf("A dashboard holds at most %d widgets.", maxWidgets))
		return invalid
	}

	ids := map[string]bool{}
	deviceIDs := []int64{}
	for i, w := range widgets {
		field := fmt.Sprintf("widgets.%d", i)
		switch {
		case w.ID == "" || len(w.ID) > 64:
			invalid.Add(field+".id", "Each widget needs an id of 1 to 64 characters.")
		case ids[w.ID]:
			invalid.Add(field+".id", "Widget ids must be unique.")
		}
		ids[w.ID] = true
		if w.Kind != models.WidgetControl && w.Kind != models.WidgetValue && w.Kind != models.WidgetChart {
			invalid.Add(field+".kind", "The kind must be control, value, or chart.")
		}
		if w.Component == "" || len(w.Component) > 64 {
			invalid.Add(field+".component", "Each widget needs a component name.")
		}
		if w.Kind == models.WidgetChart && (w.Hours < 1 || w.Hours > 168) {
			invalid.Add(field+".hours", "A chart covers 1 to 168 hours.")
		}
		if len(w.Title) > 100 || len(w.Role) > 64 {
			invalid.Add(field, "The title or role is too long.")
		}
		deviceIDs = append(deviceIDs, w.DeviceID)
	}

	if len(deviceIDs) > 0 {
		devices, err := middleware.Scoped[models.Device](r).WhereIn("id", deviceIDs).Get(r)
		if err != nil {
			invalid.Add("widgets", "Could not check the widgets' devices.")
			return invalid
		}
		owned := map[int64]bool{}
		for _, d := range devices {
			owned[d.ID] = true
		}
		for i, w := range widgets {
			if !owned[w.DeviceID] {
				invalid.Add(fmt.Sprintf("widgets.%d.device_id", i), "The device does not exist.")
			}
		}
	}

	if len(invalid) == 0 {
		return nil
	}
	return invalid
}
