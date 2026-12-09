package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createScreenTables(ctx context.Context) error {
	err := schema.Create(ctx, "device_screens", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.ForeignID("device_id").Constrained().CascadeOnDelete()
		table.String("display")
		table.Text("info_json").Default("{}")
		table.Text("spec_json").Default("{}")
		table.Text("local_spec_json").Default("{}")
		table.Integer("revision").Default(0)
		table.Integer("device_revision").Default(0)
		table.Boolean("pinned").Default(false)
		table.Text("error").Default("")
		table.Timestamps()

		table.Unique("device_id", "display")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "ui_views", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("description").Default("")
		table.Text("spec_json").Default("{}")
		table.Timestamps()

		table.Unique("team_id", "name")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "ui_assets", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("team_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.String("content_type")
		table.Integer("width")
		table.Integer("height")
		table.Integer("size_bytes")
		table.Binary("data")
		table.Timestamps()

		table.Unique("team_id", "name")
	})
}
