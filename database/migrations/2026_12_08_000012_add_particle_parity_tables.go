package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addParticleParityTables(ctx context.Context) error {
	err := schema.Alter(ctx, "devices", func(table *schema.Blueprint) {
		table.Text("variable_types_json").Default("{}")
		table.String("last_reset_reason").Default("")
		table.Boolean("safe_mode").Default(false)
		table.String("last_disconnect_reason").Default("")
		table.Timestamp("sleeping_until").Nullable()
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "device_events", func(table *schema.Blueprint) {
		table.String("content_type").Default("text/plain")
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "ota_deployments", func(table *schema.Blueprint) {
		table.Boolean("force").Default(false)
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "device_vitals", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("device_id").Constrained().CascadeOnDelete()
		table.Text("payload_json")
		table.Timestamps()

		table.Index("device_id", "id")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "ledgers", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("description").Default("")
		table.String("scope")
		table.String("direction")
		table.Timestamps()

		table.Unique("team_id", "name")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "ledger_instances", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("ledger_id").Constrained().CascadeOnDelete()
		table.String("scope_value")
		table.Text("data_json")
		table.String("updated_by").Default("")
		table.Timestamps()

		table.Unique("ledger_id", "scope_value")
	})
}
