package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createOAuthTables(ctx context.Context) error {
	err := schema.Create(ctx, "oauth_clients", func(table *schema.Blueprint) {
		table.ID()
		table.String("client_id").Unique()
		table.String("name")
		table.Text("redirect_uris_json")
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "oauth_codes", func(table *schema.Blueprint) {
		table.ID()
		table.String("code_hash").Unique()
		table.ForeignID("oauth_client_id").Constrained().CascadeOnDelete()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.Text("redirect_uri")
		table.String("code_challenge")
		table.Timestamp("expires_at")
		table.Timestamps()
	})
}
