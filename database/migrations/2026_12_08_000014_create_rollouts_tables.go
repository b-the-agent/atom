package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createRolloutsTables(ctx context.Context) error {
	if err := schema.Alter(ctx, "devices", func(table *schema.Blueprint) {
		table.Text("tags_json").Default("[]")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "rollouts", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.String("uid").Unique()
		table.ForeignID("release_id").References("firmware_releases").CascadeOnDelete()
		table.String("fleet")
		table.String("status").Default("running").Index()
		table.Integer("current_wave").Default(0)
		table.Text("halted_reason").Default("")
		table.String("created_by").Default("")
		table.Timestamp("finished_at").Nullable()
		table.Timestamps()
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "rollout_waves", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("rollout_id").Constrained().CascadeOnDelete()
		table.Integer("position")
		table.String("name")
		table.String("tag").Default("")
		table.Text("devices_json").Default("[]")
		table.Boolean("rest").Default(false)
		table.Text("checks_json").Default("[]")
		table.Integer("soak_seconds").Default(0)
		table.Integer("min_devices").Default(0)
		table.Integer("max_failures").Default(0)
		table.Integer("install_timeout_seconds").Default(0)
		table.String("status").Default("pending")
		table.Text("member_ids_json").Default("[]")
		table.Text("results_json").Default("[]")
		table.Timestamp("started_at").Nullable()
		table.Timestamp("soak_started_at").Nullable()
		table.Timestamp("finished_at").Nullable()
		table.String("continued_by").Default("")
		table.Text("note").Default("")
		table.Timestamps()

		table.Unique("rollout_id", "position")
	}); err != nil {
		return err
	}

	return schema.Alter(ctx, "ota_deployments", func(table *schema.Blueprint) {
		table.ForeignID("rollout_wave_id").Nullable().References("rollout_waves").NullOnDelete()
	})
}
