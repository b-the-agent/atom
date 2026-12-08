package ledgerinstances

import (
	"errors"
	"net/http"
	"slices"

	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/ledgers"
	"app/middleware"
	"app/models"
)

type UpdateInstance struct {
	Data    map[string]any `json:"data"`
	SetMode string         `json:"set_mode"`
}

func (f *UpdateInstance) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.SetMode, rule.In("replace", "merge")),
	)
}

func Index(r *web.Request) *web.Response {
	ledger, err := ledgers.Find(r)
	if err != nil {
		return web.Fail(err)
	}

	items, err := middleware.Scoped[models.LedgerInstance](r).
		WhereEq("ledger_id", ledger.ID).
		OrderBy("scope_value").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if middleware.CallerFrom(r).Fleet != "" {
		items = slices.DeleteFunc(items, func(inst models.LedgerInstance) bool {
			return reach(r, ledger, inst.ScopeValue) != nil
		})
	}
	for i := range items {
		items[i].Hydrate()
	}

	return web.JSON(map[string]any{"ledger": ledger, "instances": items})
}

func Show(r *web.Request) *web.Response {
	ledger, err := ledgers.Find(r)
	if err != nil {
		return web.Fail(err)
	}

	if err := reach(r, ledger, r.PathValue("scope")); err != nil {
		return web.Fail(err)
	}
	inst, err := actions.FindLedgerInstance(r, ledger, r.PathValue("scope"))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"ledger": ledger, "instance": inst})
}

// Update writes a cloud-to-device ledger instance and syncs it to the online
// devices it applies to. Device-to-cloud ledgers are written only by devices.
func Update(r *web.Request) *web.Response {
	ledger, err := ledgers.Find(r)
	if err != nil {
		return web.Fail(err)
	}
	if ledger.Direction != models.LedgerCloudToDevice {
		return web.Abortf(http.StatusConflict, "%s is written by devices", ledger.Name)
	}

	form, err := r.Validate[UpdateInstance]()
	if err != nil {
		return web.Fail(err)
	}

	scope := r.PathValue("scope")
	if err := checkScope(r, ledger, scope); err != nil {
		return web.Fail(err)
	}
	if err := reach(r, ledger, scope); err != nil {
		return web.Fail(err)
	}

	inst, err := actions.SetLedgerInstance(r, ledger, scope, form.Data, form.SetMode, middleware.CallerFrom(r).Name())
	if errors.Is(err, actions.ErrLedgerTooLarge) {
		return web.Abortf(http.StatusUnprocessableEntity, "%s", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}

	if err := actions.PushLedgerInstance(r, ledger, inst); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"ledger": ledger, "instance": inst})
}

func Destroy(r *web.Request) *web.Response {
	ledger, err := ledgers.Find(r)
	if err != nil {
		return web.Fail(err)
	}

	if err := reach(r, ledger, r.PathValue("scope")); err != nil {
		return web.Fail(err)
	}
	inst, err := actions.FindLedgerInstance(r, ledger, r.PathValue("scope"))
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &inst); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// checkScope rejects an instance name that can't match anything, such as a
// device UID from another team.
func checkScope(r *web.Request, ledger models.Ledger, scope string) error {
	switch ledger.Scope {
	case models.LedgerScopeDevice:
		_, err := middleware.Scoped[models.Device](r).WhereEq("uid", scope).First(r)

		return err
	case models.LedgerScopeTeam:
		if scope != models.LedgerScopeTeam {
			return web.Errorf(http.StatusUnprocessableEntity, "team ledgers have one instance, named %q", models.LedgerScopeTeam)
		}
	case models.LedgerScopeFleet:
		if scope == "" || len(scope) > 80 {
			return web.Errorf(http.StatusUnprocessableEntity, "fleet name must be 1 to 80 characters")
		}
	}

	return nil
}

// reach keeps a fleet-bound token to its own fleet's instance and its
// devices' instances.
func reach(r *web.Request, ledger models.Ledger, scope string) error {
	caller := middleware.CallerFrom(r)
	if caller.Fleet == "" {
		return nil
	}

	switch ledger.Scope {
	case models.LedgerScopeDevice:
		owned, err := middleware.Scoped[models.Device](r).WhereEq("uid", scope).Exists(r)
		if err != nil {
			return err
		}
		if owned {
			return nil
		}
	case models.LedgerScopeFleet:
		if scope == caller.Fleet {
			return nil
		}
	}

	return web.Errorf(http.StatusForbidden, "This token can only reach fleet %s.", caller.Fleet)
}
