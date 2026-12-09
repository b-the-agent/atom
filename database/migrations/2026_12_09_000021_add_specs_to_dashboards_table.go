package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// Dashboards become json-render specs. The widget list they replace shipped
// a day earlier with no console page, so nothing reads it.
func addSpecsToDashboardsTable(ctx context.Context) error {
	return schema.Alter(ctx, "dashboards", func(table *schema.Blueprint) {
		table.DropColumn("widgets_json")
		table.Text("spec_json").Default("{}")
		table.Integer("version").Default(1)
		table.String("slug").Nullable().Unique()
		table.Boolean("public").Default(false)
		table.Boolean("interactive").Default(false)
	})
}
