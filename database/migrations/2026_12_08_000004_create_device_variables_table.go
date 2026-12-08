package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDeviceVariablesTable(ctx context.Context) error {
	return schema.Create(ctx, "device_variables", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("device_id").Constrained().CascadeOnDelete()
		table.String("key")
		table.Text("value_json")
		table.Timestamps()

		table.Unique("device_id", "key")
	})
}
