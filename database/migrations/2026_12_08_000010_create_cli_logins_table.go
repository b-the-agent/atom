package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCLILoginsTable(ctx context.Context) error {
	return schema.Create(ctx, "cli_logins", func(table *schema.Blueprint) {
		table.ID()
		table.String("code").Unique()
		table.String("secret_hash").Unique()
		table.String("name")
		table.ForeignID("team_id").Nullable().Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().CascadeOnDelete()
		table.Timestamp("expires_at")
		table.Timestamps()
	})
}
