package deviceevents

import (
	"net/http"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type IndexQuery struct {
	Prefix   string `json:"prefix"`
	Name     string `json:"name"`
	Fleet    string `json:"fleet"`
	DeviceID *int64 `json:"device_id"`
	Limit    int    `json:"limit"`
}

type StoreEvent struct {
	Name        string `json:"name"`
	Data        string `json:"data"`
	ContentType string `json:"content_type"`
	Fleet       string `json:"fleet"`
	TTLSeconds  int    `json:"ttl_seconds"`
	Private     bool   `json:"private"`
}

func (f *StoreEvent) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(actions.MaxEventName)),
		rule.Field(&f.Fleet, rule.Max(80)),
	)
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}

	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}

	q := middleware.Scoped[models.DeviceEvent](r)
	if query.Fleet != "" {
		q = q.WhereEq("fleet", query.Fleet)
	}
	if query.DeviceID != nil {
		q = q.WhereEq("source_device_id", *query.DeviceID)
	}
	if query.Name != "" {
		q = q.WhereEq("name", query.Name)
	}
	if query.Prefix != "" && query.Prefix != "*" {
		q = q.Where("name", "like", query.Prefix+"%")
	}

	items, err := q.OrderByDesc("published_at").OrderByDesc("id").Limit(limit).Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"events": items})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreEvent]()
	if err != nil {
		return web.Fail(err)
	}

	if err := actions.ValidateClientEvent(form.Name, form.Data, form.ContentType); err != nil {
		return web.Abortf(http.StatusUnprocessableEntity, "%s", err.Error())
	}

	caller := middleware.CallerFrom(r)
	fleet := form.Fleet
	if caller.Fleet != "" {
		fleet = caller.Fleet
	}
	sourceName := caller.Name()
	var sourceDeviceID *int64

	if caller.Token != nil && caller.Token.DeviceID != nil {
		sourceDeviceID = caller.Token.DeviceID
		if d, err := middleware.Scoped[models.Device](r).Find(r, *caller.Token.DeviceID); err == nil {
			sourceName = d.Name
			if fleet == "" {
				fleet = d.Fleet
			}
		}
	}

	ev, err := actions.PublishEvent(r, actions.PublishEventInput{
		TeamID:         caller.Team.ID,
		Name:           form.Name,
		Data:           form.Data,
		ContentType:    form.ContentType,
		SourceDeviceID: sourceDeviceID,
		SourceName:     sourceName,
		Fleet:          fleet,
		TTLSeconds:     form.TTLSeconds,
		Private:        form.Private,
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{"event": ev})
}
