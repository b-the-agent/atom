package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createWebhooksTables(ctx context.Context) error {
	if err := schema.Create(ctx, "webhooks", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.String("name").Default("")
		table.Text("url")
		table.Text("secret")
		table.String("secret_hint").Default("")
		table.Text("types_json").Default("[]")
		table.Text("prefixes_json").Default("[]")
		table.Text("device_ids_json").Default("[]")
		table.Text("fleets_json").Default("[]")
		table.Boolean("enabled").Default(true)
		table.Timestamps()
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "webhook_deliveries", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("webhook_id").Constrained().CascadeOnDelete()
		table.ForeignID("device_id").Nullable().References("devices").NullOnDelete()
		table.String("event_id")
		table.String("type")
		table.Text("payload")
		table.Integer("attempts").Default(0)
		table.Integer("last_status").Default(0)
		table.Text("last_error").Default("")
		table.Timestamp("next_attempt_at").Nullable()
		table.Timestamp("delivered_at").Nullable()
		table.Timestamp("failed_at").Nullable()
		table.Timestamps()

		table.Index("next_attempt_at")
		table.Index("webhook_id", "created_at")
	})
}
