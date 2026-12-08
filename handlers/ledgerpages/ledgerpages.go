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
	fleets := []string{"default"}
	for _, d := range devices {
		targets = append(targets, ledgerDevice{ID: d.ID, UID: d.UID, Name: d.Name, Fleet: d.Fleet})
		if d.Fleet != "" && !slices.Contains(fleets, d.Fleet) {
			fleets = append(fleets, d.Fleet)
		}
	}
	slices.Sort(fleets)

	return inertia.Render("Ledgers", inertia.Props{
		"ledgers":   ledgers,
		"devices":   targets,
		"fleets":    fleets,
		"canManage": middleware.CallerFrom(r).Can(middleware.Manage),
	})
}
