package eventstream

import (
	"time"

	"go.laravel.com/web"

	"app/middleware"
	"app/services"
)

type StreamQuery struct {
	Prefix string `json:"prefix"`
	Fleet  string `json:"fleet"`
}

func Show(r *web.Request) *web.Response {
	query, err := r.Query[StreamQuery]()
	if err != nil {
		return web.Fail(err)
	}

	caller := middleware.CallerFrom(r)
	bus := services.From(r).Bus
	sub := bus.Register(caller.Team.ID, caller.Fleet, nil, "")
	bus.Subscribe(sub, query.Prefix, query.Fleet)

	events := func(yield func(web.Event) bool) {
		defer bus.Unregister(sub)

		recheck := time.NewTicker(services.From(r).StreamRecheck)
		defer recheck.Stop()

		for {
			select {
			case <-r.Done():
				return
			case <-recheck.C:
				if !caller.StillAuthorized(r) {
					return
				}
			case ev := <-sub.Events:
				if !yield(web.Event{Name: "device-event", Data: ev}) {
					return
				}
			}
		}
	}

	return web.EventStream{
		Events:          events,
		WithoutEndEvent: true,
	}.Response()
}
