package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addComponentsToDevicesTable(ctx context.Context) error {
	return schema.Alter(ctx, "devices", func(table *schema.Blueprint) {
		table.Text("components_json").Default("[]")
	})
}
