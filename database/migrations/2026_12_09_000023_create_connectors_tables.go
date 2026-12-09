package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createConnectorsTables(ctx context.Context) error {
	if err := schema.Create(ctx, "connectors", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("base_url")
		table.String("auth_type").Default("bearer")
		table.String("auth_name").Default("")
		table.Text("secret").Nullable()
		table.String("secret_hint").Default("")
		table.Timestamps()

		table.Unique("team_id", "name")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "connector_operations", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("connector_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("description").Default("")
		table.String("method").Default("GET")
		table.Text("path")
		table.Text("query_json").Default("{}")
		table.Text("body").Default("")
		table.String("result_path").Default("")
		table.Integer("max_bytes").Default(0)
		table.Timestamps()

		table.Unique("team_id", "name")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "connector_grants", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("connector_id").Constrained().CascadeOnDelete()
		table.ForeignID("operation_id").Nullable().References("connector_operations").CascadeOnDelete()
		table.String("fleet").Nullable()
		table.String("tag").Nullable()
		table.ForeignID("device_id").Nullable().References("devices").CascadeOnDelete()
		table.ForeignID("api_token_id").Nullable().References("api_tokens").CascadeOnDelete()
		table.Boolean("allow_proxy").Default(false)
		table.Integer("per_minute").Default(0)
		table.Integer("per_month").Default(0)
		table.Timestamps()
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "connector_requests", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("connector_id").Constrained().CascadeOnDelete()
		table.ForeignID("operation_id").Nullable().References("connector_operations").NullOnDelete()
		table.ForeignID("grant_id").Nullable().References("connector_grants").NullOnDelete()
		table.ForeignID("device_id").Nullable().References("devices").NullOnDelete()
		table.String("caller").Default("")
		table.String("method")
		table.Text("path")
		table.Integer("status").Default(0)
		table.Text("error").Default("")
		table.Integer("duration_ms").Default(0)
		table.Integer("bytes_in").Default(0)
		table.Integer("bytes_out").Default(0)
		table.Timestamp("created_at")

		table.Index("grant_id", "created_at")
		table.Index("team_id", "created_at")
	})
}
