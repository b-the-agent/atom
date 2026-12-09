package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addPermissionsToAPITokensTable(ctx context.Context) error {
	if err := schema.Alter(ctx, "api_tokens", func(table *schema.Blueprint) {
		table.Text("permissions_json").Default("")
		table.Timestamp("expires_at").Nullable()
		table.ForeignID("oauth_client_id").Nullable().References("oauth_clients").NullOnDelete()
		table.String("refresh_token_hash").Nullable().Unique()
		table.Timestamp("refresh_expires_at").Nullable()
	}); err != nil {
		return err
	}

	return schema.Alter(ctx, "oauth_codes", func(table *schema.Blueprint) {
		table.Text("permissions_json").Default("")
		table.ForeignID("fleet_id").Nullable().References("fleets").CascadeOnDelete()
	})
}
