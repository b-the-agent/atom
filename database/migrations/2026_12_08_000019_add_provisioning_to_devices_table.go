package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addProvisioningToDevicesTable(ctx context.Context) error {
	err := schema.Alter(ctx, "devices", func(table *schema.Blueprint) {
		table.String("approval").Default("approved")
		table.String("hardware_id").Nullable()
		table.Unique("team_id", "hardware_id")
	})
	if err != nil {
		return err
	}

	return schema.Alter(ctx, "fleets", func(table *schema.Blueprint) {
		table.Boolean("auto_approve").Default(false)
	})
}
