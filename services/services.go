package services

import (
	"context"
	"net/http"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/eventbus"
	"app/telemetry"
)

type Services struct {
	// App serves requests in process, which is how the MCP endpoint runs its tools through the API.
	App http.Handler

	Bus       *eventbus.Hub
	Telemetry *telemetry.Exporter

	// StreamRecheck is how often an open socket or event stream confirms its caller still has access.
	StreamRecheck time.Duration

	SignedOut *SignedOut
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		App:           app,
		Bus:           eventbus.New(),
		Telemetry:     telemetry.NewExporter(config.FromEnv(env).Tracing),
		StreamRecheck: env.Value("STREAM_RECHECK_INTERVAL", 30*time.Second, time.ParseDuration),
		SignedOut:     &SignedOut{at: make(map[string]time.Time)},
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
