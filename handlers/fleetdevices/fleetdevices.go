// Package fleetdevices moves devices into a fleet.
package fleetdevices

import (
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/fleets"
	"app/middleware"
	"app/models"
)

type StoreFleetDevices struct {
	DeviceIDs []int64 `json:"device_ids"`
}

func (f *StoreFleetDevices) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.DeviceIDs, rule.Required, rule.Max(500)),
	)
}

func Store(r *web.Request) *web.Response {
	fleet, err := fleets.Find(r)
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[StoreFleetDevices]()
	if err != nil {
		return web.Fail(err)
	}

	devices, err := middleware.Scoped[models.Device](r).WhereIn("id", form.DeviceIDs).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	deployments := make([]models.OTADeployment, 0)
	for i := range devices {
		if devices[i].Fleet == fleet.Name {
			continue
		}
		if err := actions.WithdrawTargetFirmware(r, devices[i]); err != nil {
			return web.Fail(err)
		}
		if err := actions.MoveDeviceTokens(r, devices[i].ID, fleet.ID); err != nil {
			return web.Fail(err)
		}
		left := devices[i].Fleet
		if err := model.Update(r, &devices[i], db.Values{"fleet": fleet.Name, "locked_release_id": (*int64)(nil)}); err != nil {
			return web.Fail(err)
		}
		actions.PublishDeviceChange(r, devices[i], actions.DeviceRemoved, left)
		actions.PublishDeviceChange(r, devices[i], actions.DeviceAdded, "")
		dep, err := actions.SyncDeviceFirmware(r, devices[i])
		if err != nil {
			return web.Fail(err)
		}
		if dep != nil {
			deployments = append(deployments, *dep)
		}
	}

	if err := actions.HydrateDevices(r, devices); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"devices": devices, "deployments": deployments})
}
