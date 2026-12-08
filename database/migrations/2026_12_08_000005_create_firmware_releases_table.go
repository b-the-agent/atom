package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createFirmwareReleasesTable(ctx context.Context) error {
	return schema.Create(ctx, "firmware_releases", func(table *schema.Blueprint) {
		table.ID()
		table.String("uid").Unique()
		table.String("version")
		table.String("platform").Default("esp32")
		table.String("fleet").Default("default").Index()
		table.String("filename")
		table.String("storage_path")
		table.String("sha256")
		table.BigInteger("size_bytes")
		table.Text("notes").Default("")
		table.Timestamps()
	})
}
