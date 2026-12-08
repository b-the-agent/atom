package migrations

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/schema"
)

var teamOwnedTables = []string{"devices", "api_tokens", "device_events", "firmware_releases", "ota_deployments"}

func addTeamToFleetTables(ctx context.Context) error {
	// The open dashboard handed every visitor an admin token that could mint more, so only device tokens survive...
	_, err := db.Table("api_tokens").WhereNull("device_id").OrWhereNe("scope", "device").Delete(ctx)
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "api_tokens", func(table *schema.Blueprint) {
		table.ForeignID("created_by").Nullable().References("users").NullOnDelete()
	})
	if err != nil {
		return err
	}

	legacyTeamID, err := createLegacyTeam(ctx)
	if err != nil {
		return err
	}

	for _, name := range teamOwnedTables {
		err := schema.Alter(ctx, name, func(table *schema.Blueprint) {
			table.ForeignID("team_id").Nullable().Constrained().CascadeOnDelete()
		})
		if err != nil {
			return err
		}

		if legacyTeamID != 0 {
			if _, err := db.Table(name).Update(ctx, db.Values{"team_id": legacyTeamID}); err != nil {
				return err
			}
		}

		err = schema.Alter(ctx, name, func(table *schema.Blueprint) {
			table.ForeignID("team_id").Change()
			table.Index("team_id")
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// Rows from before teams existed go to a team without members, claimed with team:add-member...
func createLegacyTeam(ctx context.Context) (int64, error) {
	for _, name := range teamOwnedTables {
		exists, err := db.Table(name).Exists(ctx)
		if err != nil {
			return 0, err
		}
		if !exists {
			continue
		}

		now := date.Now(ctx)

		return db.Table("teams").InsertGetID(ctx, db.Values{
			"name":       "Default",
			"slug":       "default",
			"created_at": now,
			"updated_at": now,
		})
	}

	return 0, nil
}
