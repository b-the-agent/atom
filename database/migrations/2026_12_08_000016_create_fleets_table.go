package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func createFleetsTable(ctx context.Context) error {
	err := schema.Create(ctx, "fleets", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("description").Default("")
		table.String("platform").Default("")
		table.ForeignID("firmware_release_id").Nullable().References("firmware_releases").NullOnDelete()
		table.Timestamps()

		table.Unique("team_id", "name")
	})
	if err != nil {
		return err
	}

	err = schema.Alter(ctx, "devices", func(table *schema.Blueprint) {
		table.Boolean("development").Default(false)
	})
	if err != nil {
		return err
	}

	// Fleets used to be a label on devices and releases, so every label in use becomes a fleet...
	_, err = db.Exec(ctx, `
		insert into fleets (team_id, name, created_at, updated_at)
		select distinct team_id, fleet, current_timestamp, current_timestamp from (
			select team_id, fleet from devices where fleet != ''
			union
			select team_id, fleet from firmware_releases where fleet != ''
		)
		where team_id in (select id from teams)`)

	return err
}
