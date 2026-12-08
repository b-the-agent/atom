package eventstream

import (
	"go.laravel.com/web"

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

	bus := services.From(r).Bus
	sub := bus.Register(nil, "")
	bus.Subscribe(sub, query.Prefix, query.Fleet)

	events := func(yield func(web.Event) bool) {
		defer bus.Unregister(sub)

		for {
			select {
			case <-r.Done():
				return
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
