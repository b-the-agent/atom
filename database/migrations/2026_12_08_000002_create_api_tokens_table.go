package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createAPITokensTable(ctx context.Context) error {
	return schema.Create(ctx, "api_tokens", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("token_hash").Unique()
		table.String("scope").Default("admin")
		table.ForeignID("device_id").Nullable().Constrained().CascadeOnDelete()
		table.Timestamp("last_used_at").Nullable()
		table.Timestamps()
	})
}
