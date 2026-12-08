package ledgers

import (
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

type StoreLedger struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Scope       string `json:"scope"`
	Direction   string `json:"direction"`
}

func (f *StoreLedger) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(32), rule.Regex(`^[a-z0-9][a-z0-9-]*$`)),
		rule.Field(&f.Description, rule.Max(500)),
		rule.Field(&f.Scope, rule.Required, rule.In(models.LedgerScopeDevice, models.LedgerScopeFleet, models.LedgerScopeTeam)),
		rule.Field(&f.Direction, rule.Required, rule.In(models.LedgerCloudToDevice, models.LedgerDeviceToCloud)),
	)
}

type UpdateLedger struct {
	Description validation.Sometimes[string] `json:"description"`
}

func (f *UpdateLedger) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Description, rule.Max(500)),
	)
}

func Index(r *web.Request) *web.Response {
	items, err := middleware.Scoped[models.Ledger](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"ledgers": items})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreLedger]()
	if err != nil {
		return web.Fail(err)
	}

	exists, err := middleware.Scoped[models.Ledger](r).WhereEq("name", form.Name).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if exists {
		var invalid validation.Errors
		invalid.Add("name", "A ledger with this name already exists.")

		return web.InvalidErrors(invalid)
	}

	ledger := models.Ledger{
		TeamID:      middleware.CallerFrom(r).Team.ID,
		Name:        form.Name,
		Description: form.Description,
		Scope:       form.Scope,
		Direction:   form.Direction,
	}
	if err := model.Create(r, &ledger); err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{"ledger": ledger})
}

func Show(r *web.Request) *web.Response {
	ledger, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"ledger": ledger})
}

func Update(r *web.Request) *web.Response {
	ledger, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateLedger]()
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Update(r, &ledger, db.Values{"description": form.Description}); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"ledger": ledger})
}

func Destroy(r *web.Request) *web.Response {
	ledger, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &ledger); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Find loads the caller's ledger named by the {ledger} route parameter.
func Find(r *web.Request) (models.Ledger, error) {
	return middleware.Scoped[models.Ledger](r).WhereEq("name", r.PathValue("ledger")).First(r)
}
