package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addFirmwareLockToDevicesTable(ctx context.Context) error {
	return schema.Alter(ctx, "devices", func(table *schema.Blueprint) {
		table.ForeignID("locked_release_id").Nullable().References("firmware_releases").NullOnDelete()
	})
}
