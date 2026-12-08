package feature_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"

	"app/actions"
	"app/bootstrap"
	"app/database/migrations"
	"app/models"
	"app/tests"
)

type eventCreateResp struct {
	Event models.DeviceEvent `json:"event"`
}

type eventListResp struct {
	Events []models.DeviceEvent `json:"events"`
}

// startLiveTestServer takes extra environment variables as name, value pairs.
func startLiveTestServer(t *testing.T, env ...string) (*laravel.App, *httptest.Server) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "live.sqlite")
	t.Setenv("APP_ENV", "testing")
	t.Setenv("APP_DEBUG", "true")
	t.Setenv("DATABASE_URL", "sqlite:"+dbPath)
	t.Setenv("CACHE_STORE", "memory")
	t.Setenv("SESSION_DRIVER", "memory")
	t.Setenv("QUEUE_CONNECTION", "sync")
	t.Setenv("BROADCAST_CONNECTION", "discard")
	t.Setenv("OTEL_SDK_DISABLED", "true")
	for i := 0; i+1 < len(env); i += 2 {
		t.Setenv(env[i], env[i+1])
	}

	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		t.Fatalf("laravel.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close() })

	ctx := app.Context(context.Background())
	if _, err := (db.Migrator{DB: db.From(ctx), Migrations: migrations.All}).Migrate(ctx); err != nil {
		t.Fatalf("db.Migrator.Migrate: %v", err)
	}

	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)

	return app, srv
}

func TestEventsPublishAndFilter(t *testing.T) {
	client := tests.New(t)
	_, adminToken, err := actions.CreateToken(client.Context(), "events-admin", models.TokenScopeAdmin, nil)
	if err != nil {
		t.Fatal(err)
	}
	authed := client.WithToken(adminToken)

	ev1 := authed.PostJSON("/api/v1/events", map[string]any{
		"name":  "temp/kitchen",
		"data":  `{"c":22.4}`,
		"fleet": "home",
	}).AssertCreated().JSON[eventCreateResp]()
	if ev1.Event.Name != "temp/kitchen" || ev1.Event.Fleet != "home" {
		t.Fatalf("unexpected event: %+v", ev1.Event)
	}

	authed.PostJSON("/api/v1/events", map[string]any{
		"name":  "humidity/garage",
		"data":  "55",
		"fleet": "garage",
	}).AssertCreated()

	byPrefix := authed.GetJSON("/api/v1/events?prefix=temp").AssertOK().JSON[eventListResp]()
	if len(byPrefix.Events) != 1 || byPrefix.Events[0].Name != "temp/kitchen" {
		t.Fatalf("expected 1 temp event, got %+v", byPrefix.Events)
	}

	byFleet := authed.GetJSON("/api/v1/events?fleet=garage").AssertOK().JSON[eventListResp]()
	if len(byFleet.Events) != 1 || byFleet.Events[0].Name != "humidity/garage" {
		t.Fatalf("expected 1 garage event, got %+v", byFleet.Events)
	}
}

func TestEventsSSEStream(t *testing.T) {
	app, srv := startLiveTestServer(t)
	ctx := app.Context(context.Background())

	_, adminToken, err := actions.CreateToken(ctx, "sse-admin", models.TokenScopeAdmin, nil)
	if err != nil {
		t.Fatal(err)
	}

	reqCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, srv.URL+"/api/v1/events/stream?prefix=temp&fleet=lab&token="+adminToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}

	// Publish one non-matching event and one matching event.
	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _ = actions.PublishEvent(ctx, actions.PublishEventInput{
			Name:  "humidity/lab",
			Data:  "40",
			Fleet: "lab",
		})
		_, _ = actions.PublishEvent(ctx, actions.PublishEventInput{
			Name:  "temp/bench",
			Data:  "24.1",
			Fleet: "lab",
		})
	}()

	scanner := bufio.NewScanner(resp.Body)
	var eventName, dataLine string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			eventName = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			dataLine = strings.TrimPrefix(line, "data: ")
			break
		}
	}

	if eventName != "device-event" {
		t.Fatalf("expected SSE event name device-event, got %q", eventName)
	}

	var got models.DeviceEvent
	if err := json.Unmarshal([]byte(dataLine), &got); err != nil {
		t.Fatalf("unmarshal SSE payload %q: %v", dataLine, err)
	}
	if got.Name != "temp/bench" || got.Data != "24.1" {
		t.Fatalf("unexpected SSE event: %+v", got)
	}
}
