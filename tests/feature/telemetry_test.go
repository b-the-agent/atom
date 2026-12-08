package feature_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"app/models"
	"app/services"
)

// otlpSink records the OTLP/JSON requests sent to it, by path. Laravel's own
// span exports arrive as protobuf and are ignored.
type otlpSink struct {
	mu     sync.Mutex
	bodies map[string][]map[string]any
	auth   []string
}

func (s *otlpSink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") == "application/json" {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		s.mu.Lock()
		s.bodies[r.URL.Path] = append(s.bodies[r.URL.Path], body)
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		s.mu.Unlock()
	}
	w.WriteHeader(http.StatusOK)
}

// items flattens every request to path into resource attributes plus each item.
func (s *otlpSink) items(path, resourcesKey, scopesKey, itemsKey string) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, body := range s.bodies[path] {
		for _, rs := range body[resourcesKey].([]any) {
			rs := rs.(map[string]any)
			resource := attrMap(rs["resource"].(map[string]any)["attributes"])
			for _, ss := range rs[scopesKey].([]any) {
				for _, item := range ss.(map[string]any)[itemsKey].([]any) {
					item := item.(map[string]any)
					item["_resource"] = resource
					out = append(out, item)
				}
			}
		}
	}
	return out
}

func attrMap(list any) map[string]any {
	m := map[string]any{}
	items, _ := list.([]any)
	for _, kv := range items {
		kv := kv.(map[string]any)
		for _, v := range kv["value"].(map[string]any) {
			m[kv["key"].(string)] = v
		}
	}
	return m
}

func unixNano(t *testing.T, v any) time.Time {
	t.Helper()
	n, err := strconv.ParseInt(v.(string), 10, 64)
	if err != nil {
		t.Fatalf("bad unix nano %v", v)
	}
	return time.Unix(0, n)
}

func TestDeviceTelemetryIsExportedAsOTLP(t *testing.T) {
	sink := &otlpSink{bodies: map[string][]map[string]any{}}
	collector := httptest.NewServer(sink)
	t.Cleanup(collector.Close)

	app, srv := startLiveTestServer(t,
		"OTEL_SDK_DISABLED", "false",
		"OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL,
		"OTEL_EXPORTER_OTLP_HEADERS", "authorization=Bearer%20sink-token",
	)
	appCtx := app.Context(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	team, _ := newTeam(t, appCtx)
	adminToken := newToken(t, appCtx, team, models.TokenScopeAdmin)
	post := func(path string, body any) *http.Response {
		encoded, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+path, bytes.NewReader(encoded))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp := post("/api/v1/devices", map[string]any{"name": "bench-imu", "fleet": "lab", "platform": "esp32"})
	var created deviceCreateResp
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ws?token=" + created.Token
	devConn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer devConn.CloseNow()
	readFrameOfType(t, ctx, devConn, "connected")
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type": "device.hello", "firmware_version": "1.2.3", "functions": []string{"blink"},
	}); err != nil {
		t.Fatal(err)
	}

	// A function call carries the caller's trace to the device.
	traceparents := make(chan string, 1)
	go func() {
		call := readFrameOfType(t, ctx, devConn, "function.call")
		tp, _ := call["traceparent"].(string)
		traceparents <- tp
		_ = wsjson.Write(ctx, devConn, map[string]any{"type": "function.result", "call_id": call["call_id"], "return_value": 1})
	}()
	resp = post(fmt.Sprintf("/api/v1/devices/%d/functions/blink", created.Device.ID), map[string]any{"arg": "3"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("function call returned %d", resp.StatusCode)
	}
	tp := <-traceparents
	m := regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-0[01]$`).FindStringSubmatch(tp)
	if m == nil {
		t.Fatalf("function.call traceparent = %q, want a W3C traceparent", tp)
	}
	traceID, parentID := m[1], m[2]

	// The device reports its span for that call, a log inside it, a sensor
	// record, a span with a malformed id, and what its buffer dropped.
	// Device clock: "now" is 50000 ms; the span ran from 48000 to 48500.
	before := time.Now()
	if err := wsjson.Write(ctx, devConn, map[string]any{
		"type": "telemetry",
		"now":  50000,
		"spans": []map[string]any{
			{"trace_id": traceID, "span_id": "1111222233334444", "parent_id": parentID, "name": "function blink",
				"start": 48000, "end": 48500, "status": "error", "message": "led stuck", "attrs": map[string]any{"function.return_value": -1}},
			{"trace_id": "not-hex", "span_id": "5555666677778888", "name": "bogus", "start": 1, "end": 2},
			// Started 296 ms before millis() wrapped past 2^32 and ended 1000 ms after.
			{"trace_id": traceID, "span_id": "9999aaaabbbbcccc", "name": "wifi.connect", "start": 4294967000, "end": 1000},
		},
		"logs": []map[string]any{
			{"time": 48200, "level": "warn", "body": "led current high", "trace_id": traceID, "span_id": "1111222233334444"},
		},
		"records": []map[string]any{
			{"time": 49000, "channel": "bno055", "fields": map[string]any{"heading": 182.4, "pitch": 0.6, "temp": nil}},
		},
		"dropped": map[string]any{"records": 3},
	}); err != nil {
		t.Fatal(err)
	}
	// Frames are handled in order, so the pong means the telemetry was taken.
	if err := wsjson.Write(ctx, devConn, map[string]any{"type": "ping"}); err != nil {
		t.Fatal(err)
	}
	readFrameOfType(t, ctx, devConn, "pong")
	after := time.Now()
	services.From(appCtx).Telemetry.Flush(ctx)

	spans := sink.items("/v1/traces", "resourceSpans", "scopeSpans", "spans")
	if len(spans) != 2 {
		t.Fatalf("exported %d device spans, want 2 (the malformed one dropped): %+v", len(spans), spans)
	}
	span, wrapped := spans[0], spans[1]
	if wrapped["spanId"] != "9999aaaabbbbcccc" {
		span, wrapped = wrapped, span
	}
	resource := span["_resource"].(map[string]any)
	if resource["service.name"] != "atom-device" || resource["service.version"] != "1.2.3" || resource["device.name"] != "bench-imu" {
		t.Errorf("span resource = %+v", resource)
	}
	if span["traceId"] != traceID || span["parentSpanId"] != parentID || span["spanId"] != "1111222233334444" {
		t.Errorf("span ids = %v/%v/%v, want it inside the function call's trace", span["traceId"], span["spanId"], span["parentSpanId"])
	}
	if status := span["status"].(map[string]any); status["code"] != 2.0 || status["message"] != "led stuck" {
		t.Errorf("span status = %+v", status)
	}
	attrs := attrMap(span["attributes"])
	if attrs["function.return_value"] != "-1" || attrs["device.fleet"] != "lab" {
		t.Errorf("span attributes = %+v", attrs)
	}
	start, end := unixNano(t, span["startTimeUnixNano"]), unixNano(t, span["endTimeUnixNano"])
	if end.Sub(start) != 500*time.Millisecond {
		t.Errorf("span lasted %v, want 500ms", end.Sub(start))
	}
	// It ended 1.5 s before the device built the frame, which the server received between before and after.
	if end.Before(before.Add(-1500*time.Millisecond)) || end.After(after.Add(-1500*time.Millisecond)) {
		t.Errorf("span ended at %v, want 1.5s before the frame arrived (between %v and %v)", end, before, after)
	}

	if got := unixNano(t, wrapped["endTimeUnixNano"]).Sub(unixNano(t, wrapped["startTimeUnixNano"])); got != 1296*time.Millisecond {
		t.Errorf("span across the millis() wrap lasted %v, want 1.296s", got)
	}
	if got := unixNano(t, wrapped["startTimeUnixNano"]).Sub(start); got != -48296*time.Millisecond {
		t.Errorf("span across the millis() wrap started %v after the other span, want -48.296s", got)
	}

	logs := sink.items("/v1/logs", "resourceLogs", "scopeLogs", "logRecords")
	var deviceLogs []map[string]any
	for _, l := range logs {
		if l["_resource"].(map[string]any)["service.name"] == "atom-device" {
			deviceLogs = append(deviceLogs, l)
		}
	}
	if len(deviceLogs) != 2 {
		t.Fatalf("exported %d device logs, want the warning and the dropped notice: %+v", len(deviceLogs), deviceLogs)
	}
	if l := deviceLogs[0]; l["severityNumber"] != 13.0 || l["traceId"] != traceID || l["spanId"] != "1111222233334444" ||
		l["body"].(map[string]any)["stringValue"] != "led current high" {
		t.Errorf("device log = %+v", l)
	}
	if got := unixNano(t, deviceLogs[0]["timeUnixNano"]).Sub(start); got != 200*time.Millisecond {
		t.Errorf("log written %v after the span started, want 200ms", got)
	}
	if attrs := attrMap(deviceLogs[1]["attributes"]); attrs["telemetry.dropped.records"] != "3" {
		t.Errorf("dropped notice attributes = %+v", attrs)
	}

	metrics := sink.items("/v1/metrics", "resourceMetrics", "scopeMetrics", "metrics")
	values := map[string]float64{}
	for _, metric := range metrics {
		points := metric["gauge"].(map[string]any)["dataPoints"].([]any)
		point := points[0].(map[string]any)
		values[metric["name"].(string)] = point["asDouble"].(float64)
		if got := unixNano(t, point["timeUnixNano"]).Sub(start); got != time.Second {
			t.Errorf("%s sampled %v after the span started, want 1s", metric["name"], got)
		}
	}
	if values["bno055.heading"] != 182.4 || values["bno055.pitch"] != 0.6 || len(values) != 2 {
		t.Errorf("gauges = %+v", values)
	}

	// The device page reads the same frame back from Atom's own database.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/devices/%d/telemetry", srv.URL, created.Device.ID), nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var stored struct {
		From     int64 `json:"from"`
		Step     int64 `json:"step"`
		Channels []struct {
			Name   string `json:"name"`
			Latest struct {
				Value float64 `json:"value"`
				Time  int64   `json:"time"`
			} `json:"latest"`
			Points []struct {
				T int64   `json:"t"`
				V float64 `json:"v"`
			} `json:"points"`
		} `json:"channels"`
		Spans []struct {
			SpanID     string    `json:"span_id"`
			ParentID   string    `json:"parent_id"`
			Name       string    `json:"name"`
			Status     string    `json:"status"`
			DurationMs float64   `json:"duration_ms"`
			StartedAt  time.Time `json:"started_at"`
		} `json:"spans"`
		Logs []struct {
			Level    string    `json:"level"`
			Body     string    `json:"body"`
			SpanID   string    `json:"span_id"`
			LoggedAt time.Time `json:"logged_at"`
		} `json:"logs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&stored); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || stored.Step != 15000 {
		t.Fatalf("telemetry returned %d with step %d, want 200 and 15 s buckets for the default 15 minutes", resp.StatusCode, stored.Step)
	}
	// The database keeps microseconds; the OTLP export keeps nanoseconds.
	near := func(got time.Time, want time.Time) bool { return got.Sub(want).Abs() < time.Millisecond }
	storedSpans := map[string]float64{}
	for _, s := range stored.Spans {
		storedSpans[s.SpanID] = s.DurationMs
	}
	if len(storedSpans) != 2 || storedSpans["1111222233334444"] != 500 || storedSpans["9999aaaabbbbcccc"] != 1296 {
		t.Errorf("stored span durations = %+v, want blink 500ms and the wrapped span 1296ms", storedSpans)
	}
	for _, s := range stored.Spans {
		if s.SpanID == "1111222233334444" && (s.ParentID != parentID || s.Status != "error" || !near(s.StartedAt, start)) {
			t.Errorf("stored blink span = %+v, want parent %s, error, started %v", s, parentID, start)
		}
	}
	if len(stored.Logs) != 1 || stored.Logs[0].Body != "led current high" || stored.Logs[0].Level != "warn" ||
		stored.Logs[0].SpanID != "1111222233334444" || !near(stored.Logs[0].LoggedAt, start.Add(200*time.Millisecond)) {
		t.Errorf("stored logs = %+v", stored.Logs)
	}
	latest := map[string]float64{}
	for _, c := range stored.Channels {
		latest[c.Name] = c.Latest.Value
		if !near(time.UnixMilli(c.Latest.Time), start.Add(time.Second)) {
			t.Errorf("%s read at %d, want 1s after the span started (%d)", c.Name, c.Latest.Time, start.Add(time.Second).UnixMilli())
		}
		// Each chart bucket starts at its t and lasts one step; the reading belongs in the one that holds it.
		if len(c.Points) != 1 || c.Latest.Time < c.Points[0].T || c.Latest.Time >= c.Points[0].T+stored.Step || c.Points[0].V != c.Latest.Value {
			t.Errorf("%s points = %+v, want one bucket holding the reading at %d", c.Name, c.Points, c.Latest.Time)
		}
	}
	if latest["bno055.heading"] != 182.4 || latest["bno055.pitch"] != 0.6 || len(latest) != 2 {
		t.Errorf("stored channels = %+v, want heading and pitch without the null temp", latest)
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	for _, auth := range sink.auth {
		if auth != "Bearer sink-token" {
			t.Errorf("OTLP request sent Authorization %q, want the OTEL_EXPORTER_OTLP_HEADERS token", auth)
		}
	}
}
