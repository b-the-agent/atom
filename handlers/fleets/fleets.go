package fleets

import (
	"errors"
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

type StoreFleet struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Platform    string `json:"platform"`
	AutoApprove bool   `json:"auto_approve"`
}

func (f *StoreFleet) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(80), rule.Regex(models.FleetNamePattern)),
		rule.Field(&f.Description, rule.Max(500)),
		rule.Field(&f.Platform, rule.Max(80)),
	)
}

// Description and platform may be sent blank to clear them, which a plain
// Sometimes[string] rejects as missing...
type UpdateFleet struct {
	Name        validation.Sometimes[string]  `json:"name"`
	Description validation.Sometimes[*string] `json:"description"`
	Platform    validation.Sometimes[*string] `json:"platform"`
	AutoApprove validation.Sometimes[bool]    `json:"auto_approve"`
}

func (f *UpdateFleet) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(80), rule.Regex(models.FleetNamePattern)),
		rule.Field(&f.Description, rule.Max(500)),
		rule.Field(&f.Platform, rule.Max(80)),
	)
}

func Index(r *web.Request) *web.Response {
	caller := middleware.CallerFrom(r)
	fleets, err := actions.LoadFleets(r, caller.Team.ID)
	if err != nil {
		return web.Fail(err)
	}
	if caller.Fleet != "" {
		fleets = slices.DeleteFunc(fleets, func(f models.Fleet) bool { return f.Name != caller.Fleet })
	}

	return web.JSON(map[string]any{"fleets": fleets})
}

func Store(r *web.Request) *web.Response {
	if middleware.CallerFrom(r).Fleet != "" {
		return web.Abortf(http.StatusForbidden, "A fleet token can't create fleets.")
	}

	form, err := r.Validate[StoreFleet]()
	if err != nil {
		return web.Fail(err)
	}

	if resp := rejectTakenName(r, form.Name); resp != nil {
		return resp
	}

	fleet := models.Fleet{
		TeamID:      middleware.CallerFrom(r).Team.ID,
		Name:        form.Name,
		Description: form.Description,
		Platform:    form.Platform,
		AutoApprove: form.AutoApprove,
	}
	if err := model.Create(r, &fleet); err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{"fleet": fleet})
}

func Show(r *web.Request) *web.Response {
	fleet, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"fleet": fleet})
}

func Update(r *web.Request) *web.Response {
	fleet, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateFleet]()
	if err != nil {
		return web.Fail(err)
	}

	if name, ok := form.Name.Get(); ok && name != fleet.Name {
		if middleware.CallerFrom(r).Fleet != "" {
			return web.Abortf(http.StatusForbidden, "A fleet token can't rename its fleet.")
		}
		if resp := rejectTakenName(r, name); resp != nil {
			return resp
		}
		if err := actions.RenameFleet(r, &fleet, name); err != nil {
			return web.Fail(err)
		}
	}

	updates := db.Values{}
	if description, ok := form.Description.Get(); ok {
		updates["description"] = valueOrEmpty(description)
	}
	if platform, ok := form.Platform.Get(); ok {
		updates["platform"] = valueOrEmpty(platform)
	}
	if autoApprove, ok := form.AutoApprove.Get(); ok {
		updates["auto_approve"] = autoApprove
	}
	if err := model.Update(r, &fleet, updates); err != nil {
		return web.Fail(err)
	}

	updated, err := findByName(r, fleet.Name)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"fleet": updated})
}

func Destroy(r *web.Request) *web.Response {
	if middleware.CallerFrom(r).Fleet != "" {
		return web.Abortf(http.StatusForbidden, "A fleet token can't delete fleets.")
	}

	fleet, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	if err := actions.DeleteFleet(r, fleet); err != nil {
		if errors.Is(err, actions.ErrFleetHasDevices) {
			return web.JSON(map[string]any{"message": "Move or delete this fleet's devices before deleting it."}).
				WithStatus(http.StatusConflict)
		}

		return web.Fail(err)
	}

	return web.NoContent()
}

// Find loads the caller's fleet named by the {fleet} route parameter, with its
// released firmware and device counts.
func Find(r *web.Request) (models.Fleet, error) {
	return findByName(r, r.PathValue("fleet"))
}

func findByName(r *web.Request, name string) (models.Fleet, error) {
	fleet, err := middleware.Scoped[models.Fleet](r).WhereEq("name", name).With("firmware_release").First(r)
	if err != nil {
		return models.Fleet{}, err
	}

	devices, err := middleware.Scoped[models.Device](r).WhereEq("fleet", fleet.Name).Get(r)
	if err != nil {
		return models.Fleet{}, err
	}
	fleet.Tally(devices)

	return fleet, nil
}

func valueOrEmpty(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

func rejectTakenName(r *web.Request, name string) *web.Response {
	taken, err := middleware.Scoped[models.Fleet](r).WhereEq("name", name).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if !taken {
		return nil
	}

	var invalid validation.Errors
	invalid.Add("name", "A fleet with this name already exists.")

	return web.InvalidErrors(invalid)
}
