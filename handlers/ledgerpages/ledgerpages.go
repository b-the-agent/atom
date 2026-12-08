package ledgerpages

import (
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

type ledgerDevice struct {
	ID    int64  `json:"id"`
	UID   string `json:"uid"`
	Name  string `json:"name"`
	Fleet string `json:"fleet"`
}

// Index renders the Ledgers console page. Its instances load from the JSON API.
func Index(r *web.Request) *web.Response {
	ledgers, err := middleware.Scoped[models.Ledger](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	devices, err := middleware.Scoped[models.Device](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	targets := make([]ledgerDevice, 0, len(devices))
	for _, d := range devices {
		targets = append(targets, ledgerDevice{ID: d.ID, UID: d.UID, Name: d.Name, Fleet: d.Fleet})
	}

	fleets, err := middleware.Scoped[models.Fleet](r).OrderBy("name").Pluck[string](r, "name")
	if err != nil {
		return web.Fail(err)
	}
	if !slices.Contains(fleets, models.DefaultFleet) {
		fleets = append([]string{models.DefaultFleet}, fleets...)
	}

	return inertia.Render("Ledgers", inertia.Props{
		"ledgers":   ledgers,
		"devices":   targets,
		"fleets":    fleets,
		"canManage": middleware.CallerFrom(r).Can(middleware.Manage),
	})
}
