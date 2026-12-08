package dashboard

import (
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type Stats struct {
	TotalDevices  int `json:"total_devices"`
	OnlineDevices int `json:"online_devices"`
	TotalEvents   int `json:"total_events"`
	FleetsCount   int `json:"fleets_count"`
}

func Index(r *web.Request) *web.Response {
	devices, err := model.Query[models.Device]().OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.HydrateDevices(r, devices); err != nil {
		return web.Fail(err)
	}

	recentEvents, err := model.Query[models.DeviceEvent]().
		OrderByDesc("published_at").
		OrderByDesc("id").
		Limit(50).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	totalEvents, err := model.Query[models.DeviceEvent]().Count(r)
	if err != nil {
		return web.Fail(err)
	}

	releases, err := model.Query[models.FirmwareRelease]().OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	recentDeployments, err := model.Query[models.OTADeployment]().OrderByDesc("id").Limit(50).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.HydrateDeployments(r, recentDeployments); err != nil {
		return web.Fail(err)
	}

	uiToken, err := actions.EnsureLocalUIToken(r)
	if err != nil {
		return web.Fail(err)
	}

	fleetSet := make(map[string]struct{})
	onlineCount := 0
	for _, d := range devices {
		if d.Online {
			onlineCount++
		}
		if d.Fleet != "" {
			fleetSet[d.Fleet] = struct{}{}
		}
	}

	fleets := make([]string, 0, len(fleetSet))
	for f := range fleetSet {
		fleets = append(fleets, f)
	}
	slices.Sort(fleets)

	stats := Stats{
		TotalDevices:  len(devices),
		OnlineDevices: onlineCount,
		TotalEvents:   totalEvents,
		FleetsCount:   len(fleets),
	}

	return inertia.Render("Dashboard", inertia.Props{
		"devices":      devices,
		"recentEvents": recentEvents,
		"stats":        stats,
		"apiToken":     uiToken,
		"fleets":       fleets,
		"releases":     releases,
		"deployments":  recentDeployments,
	})
}

func Show(r *web.Request) *web.Response {
	device, err := model.FromRoute[models.Device](r, "device")
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.HydrateDevice(r, &device); err != nil {
		return web.Fail(err)
	}

	deviceEvents, err := model.Query[models.DeviceEvent]().
		WhereEq("source_device_id", device.ID).
		OrderByDesc("published_at").
		OrderByDesc("id").
		Limit(50).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	releases, err := model.Query[models.FirmwareRelease]().OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	deviceDeployments, err := model.Query[models.OTADeployment]().
		WhereEq("device_id", device.ID).
		OrderByDesc("id").
		Limit(50).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.HydrateDeployments(r, deviceDeployments); err != nil {
		return web.Fail(err)
	}

	uiToken, err := actions.EnsureLocalUIToken(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("DeviceShow", inertia.Props{
		"device":       device,
		"variables":    device.Variables,
		"recentEvents": deviceEvents,
		"apiToken":     uiToken,
		"releases":     releases,
		"deployments":  deviceDeployments,
	})
}
