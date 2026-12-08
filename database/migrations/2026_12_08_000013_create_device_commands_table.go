package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDeviceCommandsTable(ctx context.Context) error {
	return schema.Create(ctx, "device_commands", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("device_id").Constrained().CascadeOnDelete()
		table.String("uid").Unique()
		table.String("command")
		table.String("status").Default("sent")
		table.Text("error_message").Default("")
		table.Timestamp("completed_at").Nullable()
		table.Timestamps()

		table.Index("device_id", "status")
	})
}
