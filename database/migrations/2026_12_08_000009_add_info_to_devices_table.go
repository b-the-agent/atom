package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addInfoToDevicesTable(ctx context.Context) error {
	return schema.Alter(ctx, "devices", func(table *schema.Blueprint) {
		table.Text("info_json").Default("{}")
		table.Timestamp("info_updated_at").Nullable()
	})
}
