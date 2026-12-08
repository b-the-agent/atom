package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDevicesTable(ctx context.Context) error {
	return schema.Create(ctx, "devices", func(table *schema.Blueprint) {
		table.ID()
		table.String("uid").Unique()
		table.String("name")
		table.String("fleet").Default("default")
		table.String("platform").Default("generic")
		table.String("firmware_version").Default("0.0.0")
		table.Boolean("online").Default(false)
		table.Timestamp("last_seen_at").Nullable()
		table.Text("functions_json").Default("[]")
		table.Text("metadata_json").Default("{}")
		table.Timestamps()
	})
}
