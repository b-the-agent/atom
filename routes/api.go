package routes

import (
	"net/http"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	laravelmiddleware "go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/clilogins"
	"app/handlers/clilogintokens"
	"app/handlers/connectorgrants"
	"app/handlers/connectoroperations"
	"app/handlers/connectorproxies"
	"app/handlers/connectorrequests"
	"app/handlers/connectors"
	"app/handlers/dashboardcatalog"
	"app/handlers/dashboards"
	"app/handlers/deviceapprovals"
	"app/handlers/devicecommands"
	"app/handlers/deviceevents"
	"app/handlers/devicefirmwarelocks"
	"app/handlers/devicefunctions"
	"app/handlers/deviceinfo"
	"app/handlers/deviceota"
	"app/handlers/devices"
	"app/handlers/devicescreens"
	"app/handlers/devicesignals"
	"app/handlers/devicetelemetry"
	"app/handlers/devicevariables"
	"app/handlers/devicevitals"
	"app/handlers/eventstream"
	"app/handlers/fleetdevices"
	"app/handlers/fleetfirmware"
	"app/handlers/fleetota"
	"app/handlers/fleets"
	"app/handlers/ledgerinstances"
	"app/handlers/ledgers"
	"app/handlers/operationinvocations"
	"app/handlers/otaapplications"
	"app/handlers/otadeployments"
	"app/handlers/provisions"
	"app/handlers/releasebinaries"
	"app/handlers/releases"
	"app/handlers/rolloutaborts"
	"app/handlers/rolloutcontinuations"
	"app/handlers/rollouts"
	"app/handlers/screenevents"
	"app/handlers/screenpreviews"
	"app/handlers/teaminvitations"
	"app/handlers/teammembers"
	"app/handlers/teams"
	"app/handlers/tokens"
	"app/handlers/uiassets"
	"app/handlers/uicatalog"
	"app/handlers/uipreviews"
	"app/handlers/uiviews"
	"app/handlers/variablehistory"
	"app/handlers/ws"
	"app/middleware"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version).Without(middleware.Authenticate{})

	route.Prefix("/v1").Group(func(v1 *routing.Router) {
		v1.Post("/cli-logins", clilogins.Store).
			Without(middleware.Authenticate{}).
			Middleware(laravelmiddleware.ThrottlePerMinute(10).WithBucket("cli-logins"))
		v1.Post("/cli-login-tokens", clilogintokens.Store).Without(middleware.Authenticate{})

		manage := v1.Middleware(middleware.Require{Ability: middleware.Manage})
		manage.Get("/tokens", tokens.Index)
		manage.Post("/tokens", tokens.Store)
		manage.Delete("/tokens/{token}", tokens.Destroy)
		manage.Patch("/team", teams.Update)
		manage.Patch("/members/{member}", teammembers.Update)
		manage.Delete("/members/{member}", teammembers.Destroy)
		manage.Get("/invitations", teaminvitations.Index)
		manage.Post("/invitations", teaminvitations.Store)
		manage.Delete("/invitations/{invitation}", teaminvitations.Destroy)
		manage.Post("/ledgers", ledgers.Store)
		manage.Patch("/ledgers/{ledger}", ledgers.Update)
		manage.Delete("/ledgers/{ledger}", ledgers.Destroy)
		manage.Get("/connectors", connectors.Index)
		manage.Post("/connectors", connectors.Store)
		manage.Get("/connectors/{connector}", connectors.Show)
		manage.Patch("/connectors/{connector}", connectors.Update)
		manage.Delete("/connectors/{connector}", connectors.Destroy)
		manage.Get("/operations", connectoroperations.Index)
		manage.Post("/operations", connectoroperations.Store)
		manage.Get("/operations/{operation}", connectoroperations.Show)
		manage.Patch("/operations/{operation}", connectoroperations.Update)
		manage.Delete("/operations/{operation}", connectoroperations.Destroy)
		manage.Get("/connector-grants", connectorgrants.Index)
		manage.Post("/connector-grants", connectorgrants.Store)
		manage.Delete("/connector-grants/{grant}", connectorgrants.Destroy)
		manage.Get("/connector-requests", connectorrequests.Index)

		operate := v1.Middleware(middleware.Require{Ability: middleware.Operate})
		operate.Get("/team", teams.Show)
		operate.Get("/members", teammembers.Index)
		operate.Get("/devices", devices.Index)
		operate.Post("/devices", devices.Store)
		operate.Get("/devices/{device}", devices.Show)
		operate.Patch("/devices/{device}", devices.Update)
		operate.Delete("/devices/{device}", devices.Destroy)

		operate.Get("/devices/{device}/variables", devicevariables.Index)
		operate.Get("/devices/{device}/variables/{key}", devicevariables.Show)
		operate.Put("/devices/{device}/variables/{key}", devicevariables.Update)
		operate.Get("/devices/{device}/variables/{key}/history", variablehistory.Index)
		operate.Post("/devices/{device}/functions/{name}", devicefunctions.Store)
		operate.Get("/devices/{device}/telemetry", devicetelemetry.Index)
		operate.Post("/devices/{device}/info", deviceinfo.Store)
		operate.Put("/devices/{device}/signal", devicesignals.Update)
		operate.Get("/devices/{device}/commands", devicecommands.Index)
		operate.Post("/devices/{device}/commands", devicecommands.Store)
		operate.Get("/devices/{device}/vitals", devicevitals.Index)
		operate.Post("/devices/{device}/vitals", devicevitals.Store)

		operate.Get("/devices/{device}/screens", devicescreens.Index)
		operate.Get("/devices/{device}/screens/{screen}", devicescreens.Show)
		operate.Put("/devices/{device}/screens/{screen}", devicescreens.Update)
		operate.Patch("/devices/{device}/screens/{screen}", devicescreens.Update)
		operate.Delete("/devices/{device}/screens/{screen}", devicescreens.Destroy)
		operate.Get("/devices/{device}/screens/{screen}/preview", screenpreviews.Show)
		operate.Get("/devices/{device}/screens/{screen}/events", screenevents.Index).Timeout(40 * time.Second)
		operate.Get("/ui/catalog", uicatalog.Show)
		operate.Post("/ui/previews", uipreviews.Store)
		operate.Get("/ui/views", uiviews.Index)
		operate.Get("/ui/views/{view}", uiviews.Show)
		operate.Put("/ui/views/{view}", uiviews.Update)
		operate.Delete("/ui/views/{view}", uiviews.Destroy)
		operate.Get("/ui/assets", uiassets.Index)
		operate.Post("/ui/assets", uiassets.Store).Limits(web.Limits{Uploads: 4 << 20})
		operate.Delete("/ui/assets/{asset}", uiassets.Destroy)

		operate.Get("/ledgers", ledgers.Index)
		operate.Get("/ledgers/{ledger}", ledgers.Show)
		operate.Get("/ledgers/{ledger}/instances", ledgerinstances.Index)
		operate.Get("/ledgers/{ledger}/instances/{scope}", ledgerinstances.Show)
		operate.Put("/ledgers/{ledger}/instances/{scope}", ledgerinstances.Update)
		operate.Delete("/ledgers/{ledger}/instances/{scope}", ledgerinstances.Destroy)

		operate.Get("/releases", releases.Index)
		// The handler reads the upload as it arrives, so a slow uploader needs more than the default 30s.
		operate.Post("/releases", releases.Store).Limits(web.Limits{Uploads: 64 << 20}).Timeout(10 * time.Minute)
		operate.Get("/releases/{release}", releases.Show)
		operate.Delete("/releases/{release}", releases.Destroy)

		operate.Get("/ota", otadeployments.Index)
		operate.Get("/devices/{device}/ota", deviceota.Index)
		operate.Post("/devices/{device}/ota", deviceota.Store)
		operate.Put("/devices/{device}/firmware-lock", devicefirmwarelocks.Update)
		operate.Put("/devices/{device}/approval", deviceapprovals.Update)
		operate.Delete("/devices/{device}/firmware-lock", devicefirmwarelocks.Destroy)
		operate.Get("/fleets", fleets.Index)
		operate.Post("/fleets", fleets.Store)
		operate.Get("/fleets/{fleet}", fleets.Show)
		operate.Patch("/fleets/{fleet}", fleets.Update)
		operate.Delete("/fleets/{fleet}", fleets.Destroy)
		operate.Put("/fleets/{fleet}/firmware", fleetfirmware.Update)
		operate.Delete("/fleets/{fleet}/firmware", fleetfirmware.Destroy)
		operate.Post("/fleets/{fleet}/devices", fleetdevices.Store)
		operate.Post("/fleets/{fleet}/ota", fleetota.Store)
		operate.Post("/ota/{deployment}/apply", otaapplications.Store)

		operate.Get("/dashboard-catalog", dashboardcatalog.Show)
		operate.Get("/dashboards", dashboards.Index)
		operate.Post("/dashboards", dashboards.Store)
		operate.Get("/dashboards/{dashboard}", dashboards.Show)
		operate.Patch("/dashboards/{dashboard}", dashboards.Update)
		operate.Delete("/dashboards/{dashboard}", dashboards.Destroy)

		operate.Get("/rollouts", rollouts.Index)
		operate.Post("/rollouts", rollouts.Store)
		operate.Get("/rollouts/{rollout}", rollouts.Show)
		operate.Post("/rollouts/{rollout}/continue", rolloutcontinuations.Store)
		operate.Post("/rollouts/{rollout}/abort", rolloutaborts.Store)

		// Device tokens reach only the routes below...
		connect := v1.Middleware(middleware.Require{Ability: middleware.Connect})
		connect.Get("/releases/{release}/binary", releasebinaries.Show)
		connect.Get("/events", deviceevents.Index)
		connect.Post("/events", deviceevents.Store)
		connect.Get("/events/stream", eventstream.Show)
		connect.Handle("GET /ws", ws.Handler())
		// Connector grants decide who may call out; the secret never leaves.
		connect.Post("/operations/{operation}/invocations", operationinvocations.Store).Timeout(time.Minute)
		connect.Match(
			[]string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete},
			"/connectors/{connector}/proxy/{path...}", connectorproxies.Handle,
		).Timeout(time.Minute)

		// ...and provisioning keys only this one.
		v1.Post("/provisions", provisions.Store).
			Middleware(laravelmiddleware.ThrottlePerMinute(30).WithBucket("provisions"))
	})
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
