// Package webhooks manages the endpoints a team's notices are posted to. The
// signing secret goes in and never comes back out.
package webhooks

import (
	"encoding/json"
	"slices"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type StoreWebhook struct {
	Name      string   `json:"name"`
	URL       string   `json:"url"`
	Secret    string   `json:"secret"`
	Types     []string `json:"types"`
	Prefixes  []string `json:"prefixes"`
	DeviceIDs []int64  `json:"device_ids"`
	Fleets    []string `json:"fleets"`
	Enabled   *bool    `json:"enabled"`
}

func (f *StoreWebhook) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Max(100)),
		rule.Field(&f.URL, rule.Required, rule.Max(2000)),
		rule.Field(&f.Secret, rule.Required, rule.Min(16), rule.Max(500)),
	)
}

type UpdateWebhook struct {
	Name      validation.Sometimes[string]   `json:"name"`
	URL       validation.Sometimes[string]   `json:"url"`
	Secret    validation.Sometimes[string]   `json:"secret"`
	Types     validation.Sometimes[[]string] `json:"types"`
	Prefixes  validation.Sometimes[[]string] `json:"prefixes"`
	DeviceIDs validation.Sometimes[[]int64]  `json:"device_ids"`
	Fleets    validation.Sometimes[[]string] `json:"fleets"`
	Enabled   validation.Sometimes[bool]     `json:"enabled"`
}

func (f *UpdateWebhook) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Max(100)),
		rule.Field(&f.URL, rule.Required, rule.Max(2000)),
		rule.Field(&f.Secret, rule.Required, rule.Min(16), rule.Max(500)),
	)
}

func Index(r *web.Request) *web.Response {
	items, err := middleware.Scoped[models.Webhook](r).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for i := range items {
		items[i].Hydrate()
	}

	return web.JSON(map[string]any{"webhooks": items, "types": models.WebhookTypes})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreWebhook]()
	if err != nil {
		return web.Fail(err)
	}
	if invalid := checkFilters(r, form.URL, form.Types, form.DeviceIDs, form.Fleets); invalid != nil {
		return invalid
	}

	hook := models.Webhook{
		TeamID:        middleware.CallerFrom(r).Team.ID,
		Name:          form.Name,
		URL:           form.URL,
		Secret:        crypt.NewEncrypted(form.Secret),
		SecretHint:    actions.SecretHint(models.ConnectorAuthBearer, form.Secret),
		TypesJSON:     encode(form.Types),
		PrefixesJSON:  encode(form.Prefixes),
		DeviceIDsJSON: encode(form.DeviceIDs),
		FleetsJSON:    encode(form.Fleets),
		Enabled:       form.Enabled == nil || *form.Enabled,
	}
	if err := model.Create(r, &hook); err != nil {
		return web.Fail(err)
	}
	hook.Hydrate()

	return web.Created(map[string]any{"webhook": hook})
}

func Show(r *web.Request) *web.Response {
	hook, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"webhook": hook})
}

func Update(r *web.Request) *web.Response {
	hook, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[UpdateWebhook]()
	if err != nil {
		return web.Fail(err)
	}

	url, types, devices, fleets := hook.URL, hook.Types, hook.DeviceIDs, hook.Fleets
	if v, ok := form.URL.Get(); ok {
		url = v
	}
	if v, ok := form.Types.Get(); ok {
		types = v
	}
	if v, ok := form.DeviceIDs.Get(); ok {
		devices = v
	}
	if v, ok := form.Fleets.Get(); ok {
		fleets = v
	}
	if invalid := checkFilters(r, url, types, devices, fleets); invalid != nil {
		return invalid
	}

	updates := db.Values{"name": form.Name, "url": form.URL, "enabled": form.Enabled}
	if v, ok := form.Types.Get(); ok {
		updates["types_json"] = encode(v)
	}
	if v, ok := form.Prefixes.Get(); ok {
		updates["prefixes_json"] = encode(v)
	}
	if v, ok := form.DeviceIDs.Get(); ok {
		updates["device_ids_json"] = encode(v)
	}
	if v, ok := form.Fleets.Get(); ok {
		updates["fleets_json"] = encode(v)
	}
	if secret, ok := form.Secret.Get(); ok {
		updates["secret"] = crypt.NewEncrypted(secret)
		updates["secret_hint"] = actions.SecretHint(models.ConnectorAuthBearer, secret)
	}
	if err := model.Update(r, &hook, updates); err != nil {
		return web.Fail(err)
	}
	hook.Hydrate()

	return web.JSON(map[string]any{"webhook": hook})
}

func Destroy(r *web.Request) *web.Response {
	hook, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &hook); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Find loads the caller's webhook named by the {webhook} route parameter.
func Find(r *web.Request) (models.Webhook, error) {
	hook, err := middleware.Scoped[models.Webhook](r).FromRoute(r, "webhook")
	hook.Hydrate()
	return hook, err
}

func checkFilters(r *web.Request, url string, types []string, devices []int64, fleets []string) *web.Response {
	var invalid validation.Errors
	if err := actions.CheckConnectorURL(r, url); err != nil {
		invalid.Add("url", "Use an https URL without a user, password, query, or fragment.")
	}
	for _, t := range types {
		if !slices.Contains(models.WebhookTypes, t) {
			invalid.Add("types", "Unknown type "+t+".")
		}
	}
	if len(devices) > 0 {
		n, err := middleware.Scoped[models.Device](r).WhereIn("id", devices).Count(r)
		if err != nil {
			return web.Fail(err)
		}
		if int(n) != len(slices.Compact(slices.Sorted(slices.Values(devices)))) {
			invalid.Add("device_ids", "Every device must belong to this team.")
		}
	}
	if len(fleets) > 0 {
		n, err := middleware.Scoped[models.Fleet](r).WhereIn("name", fleets).Count(r)
		if err != nil {
			return web.Fail(err)
		}
		if int(n) != len(slices.Compact(slices.Sorted(slices.Values(fleets)))) {
			invalid.Add("fleets", "Every fleet must belong to this team.")
		}
	}
	if len(invalid) > 0 {
		return web.InvalidErrors(invalid)
	}
	return nil
}

func encode[T any](v []T) string {
	if v == nil {
		v = []T{}
	}
	encoded, _ := json.Marshal(v)
	return string(encoded)
}
