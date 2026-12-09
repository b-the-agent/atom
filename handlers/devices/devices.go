package devices

import (
	"encoding/json"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type IndexQuery struct {
	Fleet    string `json:"fleet"`
	Tag      string `json:"tag"`
	Approval string `json:"approval"`
}

type StoreDevice struct {
	Name            string         `json:"name"`
	Fleet           string         `json:"fleet"`
	Platform        string         `json:"platform"`
	FirmwareVersion string         `json:"firmware_version"`
	Tags            []string       `json:"tags"`
	Metadata        map[string]any `json:"metadata"`
}

func (f *StoreDevice) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Fleet, rule.Max(80), rule.Regex(models.FleetNamePattern)),
		rule.Field(&f.Platform, rule.Max(80)),
		rule.Field(&f.FirmwareVersion, rule.Max(64)),
	)
}

type UpdateDevice struct {
	Name            validation.Sometimes[string]         `json:"name"`
	Fleet           validation.Sometimes[string]         `json:"fleet"`
	Platform        validation.Sometimes[string]         `json:"platform"`
	FirmwareVersion validation.Sometimes[string]         `json:"firmware_version"`
	Development     validation.Sometimes[bool]           `json:"development"`
	Functions       validation.Sometimes[[]string]       `json:"functions"`
	Tags            validation.Sometimes[[]string]       `json:"tags"`
	Metadata        validation.Sometimes[map[string]any] `json:"metadata"`
}

func (f *UpdateDevice) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Fleet, rule.Required, rule.Max(80), rule.Regex(models.FleetNamePattern)),
		rule.Field(&f.Platform, rule.Required, rule.Max(80)),
		rule.Field(&f.FirmwareVersion, rule.Required, rule.Max(64)),
	)
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[IndexQuery]()
	if err != nil {
		return web.Fail(err)
	}

	q := middleware.Scoped[models.Device](r)
	if query.Fleet != "" {
		q = q.WhereEq("fleet", query.Fleet)
	}
	if query.Approval != "" {
		q = q.WhereEq("approval", query.Approval)
	}

	items, err := q.OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	if query.Tag != "" {
		items = slices.DeleteFunc(items, func(d models.Device) bool {
			return !slices.Contains(d.DecodeTags(), query.Tag)
		})
	}

	if err := actions.HydrateDevices(r, items); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"devices": items})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreDevice]()
	if err != nil {
		return web.Fail(err)
	}

	uid, err := actions.GenerateDeviceUID()
	if err != nil {
		return web.Fail(err)
	}

	caller := middleware.CallerFrom(r)
	team := caller.Team
	fleetName, ok := caller.InFleet(form.Fleet)
	if !ok {
		return web.Abortf(http.StatusForbidden, "This token can only add devices to fleet %s.", caller.Fleet)
	}

	fleet, err := actions.EnsureFleet(r, team.ID, fleetName)
	if err != nil {
		return web.Fail(err)
	}
	platform := form.Platform
	if platform == "" {
		platform = "generic"
	}
	firmware := form.FirmwareVersion
	if firmware == "" {
		firmware = "0.0.0"
	}

	metaJSON := "{}"
	if form.Metadata != nil {
		if b, err := json.Marshal(form.Metadata); err == nil {
			metaJSON = string(b)
		}
	}

	tagsJSON, err := json.Marshal(actions.NormalizeTags(form.Tags))
	if err != nil {
		return web.Fail(err)
	}

	device := models.Device{
		TeamID:          team.ID,
		UID:             uid,
		Name:            form.Name,
		Fleet:           fleet.Name,
		Platform:        platform,
		FirmwareVersion: firmware,
		FunctionsJSON:   "[]",
		MetadataJSON:    metaJSON,
		TagsJSON:        string(tagsJSON),
	}
	if err := model.Create(r, &device); err != nil {
		return web.Fail(err)
	}

	// A fleet-bound caller's devices stay in its fleet, or their tokens would reach the whole team.
	token := models.APIToken{TeamID: team.ID, Name: device.Name + " device token", Scope: models.TokenScopeDevice, DeviceID: &device.ID}
	if caller.Fleet != "" {
		token.FleetID = &fleet.ID
	}
	_, plaintext, err := actions.IssueToken(r, token)
	if err != nil {
		return web.Fail(err)
	}

	device.Hydrate(nil)
	actions.PublishDeviceChange(r, device, actions.DeviceAdded, "")

	return web.Created(map[string]any{
		"device": device,
		"token":  plaintext,
	})
}

func Show(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	if err := actions.HydrateDevice(r, &device); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"device": device})
}

func Update(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateDevice]()
	if err != nil {
		return web.Fail(err)
	}

	updates := db.Values{
		"name":             form.Name,
		"fleet":            form.Fleet,
		"platform":         form.Platform,
		"firmware_version": form.FirmwareVersion,
		"development":      form.Development,
	}

	fleet, moving := form.Fleet.Get()
	moving = moving && fleet != device.Fleet
	if moving && middleware.CallerFrom(r).Fleet != "" {
		return web.Abortf(http.StatusForbidden, "This token can't move devices out of fleet %s.", device.Fleet)
	}
	if moving {
		target, err := actions.EnsureFleet(r, device.TeamID, fleet)
		if err != nil {
			return web.Fail(err)
		}
		if err := actions.MoveDeviceTokens(r, device.ID, target.ID); err != nil {
			return web.Fail(err)
		}
		// A lock belongs to the fleet the device leaves...
		updates["locked_release_id"] = (*int64)(nil)
	}
	if development, ok := form.Development.Get(); moving || (ok && development && !device.Development) {
		if err := actions.WithdrawTargetFirmware(r, device); err != nil {
			return web.Fail(err)
		}
	}

	if fns, ok := form.Functions.Get(); ok {
		b, err := json.Marshal(fns)
		if err != nil {
			return web.Fail(err)
		}
		updates["functions_json"] = string(b)
	}
	if tags, ok := form.Tags.Get(); ok {
		b, err := json.Marshal(actions.NormalizeTags(tags))
		if err != nil {
			return web.Fail(err)
		}
		updates["tags_json"] = string(b)
	}
	if meta, ok := form.Metadata.Get(); ok {
		b, err := json.Marshal(meta)
		if err != nil {
			return web.Fail(err)
		}
		updates["metadata_json"] = string(b)
	}

	left := device.Fleet
	if err := model.Update(r, &device, updates); err != nil {
		return web.Fail(err)
	}

	updated, err := middleware.Scoped[models.Device](r).Find(r, device.ID)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := actions.SyncDeviceFirmware(r, updated); err != nil {
		return web.Fail(err)
	}
	if err := actions.HydrateDevice(r, &updated); err != nil {
		return web.Fail(err)
	}
	if moving {
		actions.PublishDeviceChange(r, updated, actions.DeviceRemoved, left)
		actions.PublishDeviceChange(r, updated, actions.DeviceAdded, "")
	} else {
		actions.PublishDeviceChange(r, updated, actions.DeviceUpdated, "")
	}

	return web.JSON(map[string]any{"device": updated})
}

func Destroy(r *web.Request) *web.Response {
	device, err := middleware.Scoped[models.Device](r).FromRoute(r, "device")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &device); err != nil {
		return web.Fail(err)
	}
	actions.PublishDeviceChange(r, device, actions.DeviceRemoved, "")

	return web.NoContent()
}
