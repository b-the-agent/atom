// Package connectorgrants decides which devices and apps may use a
// connector, and how often.
package connectorgrants

import (
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

type StoreGrant struct {
	Connector  string  `json:"connector"`
	Operation  *string `json:"operation"`
	Fleet      *string `json:"fleet"`
	Tag        *string `json:"tag"`
	Device     *int64  `json:"device"`
	APIToken   *int64  `json:"api_token"`
	AllowProxy bool    `json:"allow_proxy"`
	PerMinute  int     `json:"per_minute"`
	PerMonth   int     `json:"per_month"`
}

func (f *StoreGrant) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Connector, rule.Required),
		rule.Field(&f.PerMinute, rule.Min(0), rule.Max(6000)),
		rule.Field(&f.PerMonth, rule.Min(0)),
	)
}

func Index(r *web.Request) *web.Response {
	items, err := middleware.Scoped[models.ConnectorGrant](r).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"grants": items})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreGrant]()
	if err != nil {
		return web.Fail(err)
	}

	var invalid validation.Errors
	connector, err := middleware.Scoped[models.Connector](r).WhereEq("name", form.Connector).First(r)
	if db.IsNotFound(err) {
		invalid.Add("connector", "No connector has this name.")
	} else if err != nil {
		return web.Fail(err)
	}

	grant := models.ConnectorGrant{
		TeamID:      middleware.CallerFrom(r).Team.ID,
		ConnectorID: connector.ID,
		Fleet:       form.Fleet,
		Tag:         form.Tag,
		AllowProxy:  form.AllowProxy,
		PerMinute:   form.PerMinute,
		PerMonth:    form.PerMonth,
	}

	subjects := 0
	for _, set := range []bool{form.Fleet != nil, form.Tag != nil, form.Device != nil, form.APIToken != nil} {
		if set {
			subjects++
		}
	}
	if subjects > 1 {
		invalid.Add("fleet", "A grant names one of fleet, tag, device, or api_token.")
	}
	if form.Operation != nil {
		op, err := middleware.Scoped[models.ConnectorOperation](r).
			WhereEq("name", *form.Operation).
			WhereEq("connector_id", connector.ID).
			First(r)
		if db.IsNotFound(err) {
			invalid.Add("operation", "This connector has no operation with this name.")
		} else if err != nil {
			return web.Fail(err)
		}
		grant.OperationID = &op.ID
		if form.AllowProxy {
			invalid.Add("allow_proxy", "The proxy needs a grant for the whole connector.")
		}
	}
	if form.Fleet != nil {
		exists, err := middleware.Scoped[models.Fleet](r).WhereEq("name", *form.Fleet).Exists(r)
		if err != nil {
			return web.Fail(err)
		}
		if !exists {
			invalid.Add("fleet", "No fleet has this name.")
		}
	}
	if form.Device != nil {
		device, err := middleware.Scoped[models.Device](r).Find(r, *form.Device)
		if db.IsNotFound(err) {
			invalid.Add("device", "No device has this ID.")
		} else if err != nil {
			return web.Fail(err)
		}
		grant.DeviceID = &device.ID
	}
	if form.APIToken != nil {
		token, err := middleware.Scoped[models.APIToken](r).Find(r, *form.APIToken)
		if db.IsNotFound(err) {
			invalid.Add("api_token", "No API token has this ID.")
		} else if err != nil {
			return web.Fail(err)
		}
		grant.APITokenID = &token.ID
	}
	if len(invalid) > 0 {
		return web.InvalidErrors(invalid)
	}

	if err := model.Create(r, &grant); err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{"grant": grant})
}

func Destroy(r *web.Request) *web.Response {
	grant, err := middleware.Scoped[models.ConnectorGrant](r).FromRoute(r, "grant")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &grant); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
