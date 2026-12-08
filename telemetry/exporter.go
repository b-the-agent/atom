// Package telemetry sends OpenTelemetry logs, metrics, and device spans as
// OTLP/HTTP JSON to the collector the app already exports its traces to.
// Laravel exports the server's own spans; this package covers what it does
// not: the server's log lines and everything devices report.
package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.laravel.com/config"
)

const (
	Traces  = "traces"
	Logs    = "logs"
	Metrics = "metrics"
)

const flushEvery = 2 * time.Second

// Exporter batches resource entries and posts them every couple of seconds.
// It uses a plain http.Client, not Laravel's, so its own requests never show
// up as spans or log lines that would then be exported again.
type Exporter struct {
	endpoints map[string]string
	headers   map[string]string
	client    *http.Client

	mu      sync.Mutex
	pending map[string][]entry
	queued  int
	start   sync.Once
	warned  time.Time
}

type entry struct {
	resource []KeyValue
	scope    string
	items    any
}

// NewExporter reads the same OTEL_* settings Laravel uses for traces. Logs and
// metrics go next to the traces endpoint when it ends in /v1/traces, as it does
// whenever OTEL_EXPORTER_OTLP_ENDPOINT is set. With no endpoint, it drops
// everything.
func NewExporter(cfg config.Tracing) *Exporter {
	e := &Exporter{
		endpoints: map[string]string{},
		headers:   cfg.Headers,
		client:    &http.Client{Timeout: 10 * time.Second},
		pending:   map[string][]entry{},
	}
	if cfg.Endpoint == "" {
		return e
	}
	e.endpoints[Traces] = cfg.Endpoint
	if base, ok := strings.CutSuffix(cfg.Endpoint, "/v1/traces"); ok {
		e.endpoints[Logs] = base + "/v1/logs"
		e.endpoints[Metrics] = base + "/v1/metrics"
	}

	return e
}

func (e *Exporter) Enabled(signal string) bool {
	return e != nil && e.endpoints[signal] != ""
}

const maxQueued = 20_000

// Add queues n items (spans, log records, or data points) that share a
// resource and scope. It never blocks: once too much is waiting, new items are
// dropped.
func (e *Exporter) Add(signal string, resource []KeyValue, scope string, items any, n int) {
	if !e.Enabled(signal) {
		return
	}
	e.start.Do(func() { go e.run() })

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.queued+n > maxQueued {
		return
	}
	e.pending[signal] = append(e.pending[signal], entry{resource, scope, items})
	e.queued += n
}

func (e *Exporter) run() {
	for range time.Tick(flushEvery) {
		e.Flush(context.Background())
	}
}

// Flush posts everything queued so far.
func (e *Exporter) Flush(ctx context.Context) {
	e.mu.Lock()
	pending := e.pending
	e.pending = map[string][]entry{}
	e.queued = 0
	e.mu.Unlock()

	for signal, entries := range pending {
		if err := e.post(ctx, signal, body(signal, entries)); err != nil {
			e.warn(signal, err)
		}
	}
}

// body builds one request, merging entries that share a resource so a burst
// of server log lines carries the service's attributes once.
func body(signal string, entries []entry) map[string]any {
	type group struct {
		resource []KeyValue
		scopes   []map[string]any
	}
	var order []string
	groups := map[string]*group{}
	for _, en := range entries {
		key, _ := json.Marshal(en.resource)
		g, ok := groups[string(key)]
		if !ok {
			g = &group{resource: en.resource}
			groups[string(key)] = g
			order = append(order, string(key))
		}
		g.scopes = append(g.scopes, map[string]any{
			"scope":          map[string]string{"name": en.scope},
			itemsKey[signal]: en.items,
		})
	}

	resources := make([]map[string]any, 0, len(order))
	for _, key := range order {
		g := groups[key]
		resources = append(resources, map[string]any{
			"resource":        map[string]any{"attributes": g.resource},
			scopesKey[signal]: g.scopes,
		})
	}

	return map[string]any{resourcesKey[signal]: resources}
}

var (
	resourcesKey = map[string]string{Traces: "resourceSpans", Logs: "resourceLogs", Metrics: "resourceMetrics"}
	scopesKey    = map[string]string{Traces: "scopeSpans", Logs: "scopeLogs", Metrics: "scopeMetrics"}
	itemsKey     = map[string]string{Traces: "spans", Logs: "logRecords", Metrics: "metrics"}
)

func (e *Exporter) post(ctx context.Context, signal string, payload any) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoints[signal], bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for name, value := range e.headers {
		req.Header.Set(name, value)
	}
	res, err := e.client.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}

	return nil
}

// warn logs at most one export failure a minute; the warning is itself a log
// line this exporter will try to send.
func (e *Exporter) warn(signal string, err error) {
	e.mu.Lock()
	quiet := time.Since(e.warned) < time.Minute
	if !quiet {
		e.warned = time.Now()
	}
	e.mu.Unlock()
	if !quiet {
		slog.Warn("telemetry export failed", "signal", signal, "error", err.Error())
	}
}
