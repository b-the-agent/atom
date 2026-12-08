package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDeviceTelemetryTables(ctx context.Context) error {
	if err := schema.Create(ctx, "device_logs", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("device_id").Constrained().CascadeOnDelete()
		table.Timestamp("logged_at").Index()
		table.String("level")
		table.Text("body")
		table.String("trace_id")
		table.String("span_id")
		table.JSON("attrs")

		table.Index("device_id", "logged_at")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "device_spans", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("device_id").Constrained().CascadeOnDelete()
		table.String("trace_id")
		table.String("span_id")
		table.String("parent_id")
		table.String("name")
		table.Timestamp("started_at").Index()
		table.Double("duration_ms")
		table.String("status")
		table.Text("message")
		table.JSON("attrs")

		table.Index("device_id", "started_at")
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "device_readings", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("device_id").Constrained().CascadeOnDelete()
		table.Timestamp("read_at").Index()
		table.String("channel")
		table.JSON("fields")

		table.Index("device_id", "read_at")
	})
}
