package screenevents

import (
	"time"

	"go.laravel.com/web"

	"app/actions"
	"app/handlers/devicescreens"
)

// IndexQuery reads events after the event id after (all new ones when
// omitted), waiting up to wait seconds (at most 25) for the first.
type IndexQuery struct {
	After *int64 `json:"after"`
	Wait  int    `json:"wait"`
}

// Index lists what the user did on the screen: presses and changes inside
// generative regions, and emit actions.
func Index(r *web.Request) *web.Response {
	device, screen, resp := devicescreens.Find(r)
	if resp != nil {
		return resp
	}
	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}
	after := int64(-1)
	if query.After != nil {
		after = *query.After
	}
	wait := time.Duration(min(max(query.Wait, 0), 25)) * time.Second

	events, cursor, err := actions.ScreenEvents(r, device, screen.Display, after, wait)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"events": events, "cursor": cursor})
}
