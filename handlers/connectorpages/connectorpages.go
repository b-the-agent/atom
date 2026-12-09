package connectorpages

import (
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

type grantDevice struct {
	ID   int64  `json:"id"`
	UID  string `json:"uid"`
	Name string `json:"name"`
}

type grantToken struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Scope string `json:"scope"`
}

// Index renders the Connectors console page. Connectors hold the team's
// credentials, so members see only an explanation; recent calls load from the
// JSON API.
func Index(r *web.Request) *web.Response {
	if !middleware.CallerFrom(r).Can(middleware.Manage) {
		return inertia.Render("Connectors", inertia.Props{
			"connectors": []models.Connector{},
			"operations": []models.ConnectorOperation{},
			"grants":     []models.ConnectorGrant{},
			"devices":    []grantDevice{},
			"fleets":     []string{},
			"tags":       []string{},
			"apiTokens":  []grantToken{},
			"canManage":  false,
		})
	}

	connectors, err := middleware.Scoped[models.Connector](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	operations, err := middleware.Scoped[models.ConnectorOperation](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for i := range operations {
		operations[i].Hydrate()
	}

	grants, err := middleware.Scoped[models.ConnectorGrant](r).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	all, err := middleware.Scoped[models.Device](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	devices := make([]grantDevice, 0, len(all))
	tags := make([]string, 0)
	for _, d := range all {
		devices = append(devices, grantDevice{ID: d.ID, UID: d.UID, Name: d.Name})
		for _, tag := range d.DecodeTags() {
			if !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
	}
	slices.Sort(tags)

	fleets, err := middleware.Scoped[models.Fleet](r).OrderBy("name").Pluck[string](r, "name")
	if err != nil {
		return web.Fail(err)
	}

	tokens, err := middleware.Scoped[models.APIToken](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	apiTokens := make([]grantToken, 0, len(tokens))
	for _, t := range tokens {
		apiTokens = append(apiTokens, grantToken{ID: t.ID, Name: t.Name, Scope: t.Scope})
	}

	return inertia.Render("Connectors", inertia.Props{
		"connectors": connectors,
		"operations": operations,
		"grants":     grants,
		"devices":    devices,
		"fleets":     fleets,
		"tags":       tags,
		"apiTokens":  apiTokens,
		"canManage":  true,
	})
}
