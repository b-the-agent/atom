package migrations

import (
	"context"

	"go.laravel.com/db"
)

// Production had device_variables rows for a deleted device. SQLite checks every
// foreign key before a migration commits, so those rows failed each later migration.
func deleteOrphanedRows(ctx context.Context) error {
	type orphan struct {
		Table string `db:"table"`
		RowID int64  `db:"rowid"`
	}
	orphans, err := db.Select[orphan](ctx, `select "table", rowid from pragma_foreign_key_check`)
	if err != nil {
		return err
	}

	for _, o := range orphans {
		if _, err := db.Table(o.Table).Where("rowid", "=", o.RowID).Delete(ctx); err != nil {
			return err
		}
	}

	return nil
}
