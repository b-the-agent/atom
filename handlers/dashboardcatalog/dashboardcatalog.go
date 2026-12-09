// Package dashboardcatalog serves the prompt agents use to build dashboards:
// the components and actions the console's dashboard plugins register.
// `bun run dashboards:catalog` regenerates catalog.md from the plugins.
package dashboardcatalog

import (
	_ "embed"

	"go.laravel.com/web"
)

//go:embed catalog.md
var catalog string

func Show(r *web.Request) *web.Response {
	return web.JSON(map[string]any{"catalog": catalog})
}
