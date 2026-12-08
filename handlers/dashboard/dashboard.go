package dashboard

import (
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type Stats struct {
	TotalDevices  int `json:"total_devices"`
	OnlineDevices int `json:"online_devices"`
	TotalEvents   int `json:"total_events"`
	FleetsCount   int `json:"fleets_count"`
}

func Index(r *web.Request) *web.Response {
	devices, err := middleware.Scoped[models.Device](r).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.HydrateDevices(r, devices); err != nil {
		return web.Fail(err)
	}

	recentEvents, err := middleware.Scoped[models.DeviceEvent](r).
		OrderByDesc("published_at").
		OrderByDesc("id").
		Limit(50).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	totalEvents, err := middleware.Scoped[models.DeviceEvent](r).Count(r)
	if err != nil {
		return web.Fail(err)
	}

	releases, err := middleware.Scoped[models.FirmwareRelease](r).OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	recentDeployments, err := middleware.Scoped[models.OTADeployment](r).OrderByDesc("id").Limit(50).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.HydrateDeployments(r, recentDeployments); err != nil {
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
		"fleets":       fleets,
		"releases":     releases,
		"deployments":  recentDeployments,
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

	deviceEvents, err := middleware.Scoped[models.DeviceEvent](r).
		WhereEq("source_device_id", device.ID).
		OrderByDesc("published_at").
		OrderByDesc("id").
		Limit(50).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	releases, err := middleware.Scoped[models.FirmwareRelease](r).OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	deviceDeployments, err := middleware.Scoped[models.OTADeployment](r).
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

	return inertia.Render("DeviceShow", inertia.Props{
		"device":       device,
		"variables":    device.Variables,
		"recentEvents": deviceEvents,
		"releases":     releases,
		"deployments":  deviceDeployments,
	})
}
