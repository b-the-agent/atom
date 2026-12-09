package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDashboardsTables(ctx context.Context) error {
	err := schema.Create(ctx, "dashboards", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("widgets_json").Default("[]")
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "variable_samples", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("device_id").Constrained().CascadeOnDelete()
		table.String("key")
		table.Double("value")
		table.Timestamp("sampled_at").Index()

		table.Index("device_id", "key", "sampled_at")
	})
}
