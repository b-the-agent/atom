package commands

import (
	"context"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// ResetPresence marks every device offline. A restart drops each device's socket without
// running its offline cleanup, so the server runs this before it starts listening and
// devices come back online as they reconnect.
type ResetPresence struct{}

func (*ResetPresence) Name() string        { return "devices:reset-presence" }
func (*ResetPresence) Description() string { return "Mark every device offline until it reconnects" }

func (*ResetPresence) Run(ctx context.Context, c *console.Console) error {
	n, err := model.Query[models.Device]().WhereEq("online", true).Update(ctx, db.Values{"online": false})
	if err != nil {
		return err
	}
	c.Line(fmt.Sprintf("Marked %d devices offline.", n))

	return nil
}
