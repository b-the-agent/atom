package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDeviceEventsTable(ctx context.Context) error {
	return schema.Create(ctx, "device_events", func(table *schema.Blueprint) {
		table.ID()
		table.String("name").Index()
		table.Text("data")
		table.ForeignID("source_device_id").Nullable().References("devices").NullOnDelete()
		table.String("source_name")
		table.String("fleet").Default("default").Index()
		table.Integer("ttl_seconds").Default(60)
		table.Boolean("private").Default(false)
		table.Timestamp("published_at").Index()
		table.Timestamps()
	})
}
