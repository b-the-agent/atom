package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addFleetToAPITokensTable(ctx context.Context) error {
	return schema.Alter(ctx, "api_tokens", func(table *schema.Blueprint) {
		table.ForeignID("fleet_id").Nullable().References("fleets").CascadeOnDelete()
	})
}
