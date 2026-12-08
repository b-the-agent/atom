package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createOTADeploymentsTable(ctx context.Context) error {
	return schema.Create(ctx, "ota_deployments", func(table *schema.Blueprint) {
		table.ID()
		table.String("uid").Unique()
		table.ForeignID("release_id").References("firmware_releases").CascadeOnDelete()
		table.ForeignID("device_id").References("devices").CascadeOnDelete()
		table.String("status").Default("pending").Index()
		table.Integer("progress").Default(0)
		table.Text("error_message").Default("")
		table.Timestamp("started_at").Nullable()
		table.Timestamp("completed_at").Nullable()
		table.Timestamps()

		table.Index("device_id", "status")
		table.Index("release_id")
	})
}
