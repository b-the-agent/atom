package telemetry

import (
	"fmt"
	"regexp"
	"sort"
	"time"

	"app/models"
)

// DeviceService is the service.name every device's telemetry is exported under.
const DeviceService = "atom-device"

const deviceScope = "atom.firmware"

// DeviceSpan, DeviceLog, and DeviceRecord are what the firmware SDK sends in
// a telemetry frame. Times are the device's millis() when it happened.
type DeviceSpan struct {
	TraceID  string         `json:"trace_id"`
	SpanID   string         `json:"span_id"`
	ParentID string         `json:"parent_id,omitempty"`
	Name     string         `json:"name"`
	Start    int64          `json:"start"`
	End      int64          `json:"end"`
	Status   string         `json:"status,omitempty"`
	Message  string         `json:"message,omitempty"`
	Attrs    map[string]any `json:"attrs,omitempty"`
}

type DeviceLog struct {
	Time    int64          `json:"time"`
	Level   string         `json:"level"`
	Body    string         `json:"body"`
	TraceID string         `json:"trace_id,omitempty"`
	SpanID  string         `json:"span_id,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
}

type DeviceRecord struct {
	Time    int64               `json:"time"`
	Channel string              `json:"channel"`
	Fields  map[string]*float64 `json:"fields"`
}

type Dropped struct {
	Spans   int `json:"spans"`
	Logs    int `json:"logs"`
	Records int `json:"records"`
}

// MaxPerFrame bounds what one frame can queue or store, so a device token
// cannot fill the server's memory.
const MaxPerFrame = 256

// DeviceBatch is one telemetry frame. Now is the device's millis() when it
// built the frame, which places every other time on the server's clock.
type DeviceBatch struct {
	Now     int64
	Spans   []DeviceSpan
	Logs    []DeviceLog
	Records []DeviceRecord
	Dropped Dropped
}

var (
	traceID = regexp.MustCompile(`^[0-9a-f]{32}$`)
	spanID  = regexp.MustCompile(`^[0-9a-f]{16}$`)
	allZero = regexp.MustCompile(`^0+$`)
	name    = regexp.MustCompile(`^[A-Za-z0-9_.\-]{1,64}$`)
)

func validID(re *regexp.Regexp, id string) bool {
	return re.MatchString(id) && !allZero.MatchString(id)
}

// ValidTraceID and ValidSpanID report whether a device sent a well-formed,
// non-zero W3C id.
func ValidTraceID(id string) bool { return validID(traceID, id) }
func ValidSpanID(id string) bool  { return validID(spanID, id) }

// ValidName reports whether a record channel or field name is usable as a
// metric name.
func ValidName(s string) bool { return name.MatchString(s) }

// At places a device millis() time on the server's clock. Device times are
// uint32 millis(); unsigned subtraction survives the 49.7-day wraparound and
// keeps every time within that window of the frame.
func (b DeviceBatch) At(receivedAt time.Time, millis int64) time.Time {
	age := uint32(b.Now) - uint32(millis)
	return receivedAt.Add(-time.Duration(age) * time.Millisecond)
}

// Duration is how long a span that started and ended at these device times lasted.
func Duration(start, end int64) time.Duration {
	return time.Duration(uint32(end)-uint32(start)) * time.Millisecond
}

// ExportDevice converts a device's telemetry frame to OTLP and queues it.
// Spans become spans, log lines become log records, and each record field
// becomes a gauge named channel.field. Every item also carries the device's
// attributes so a viewer can filter by device without reading the resource.
func (e *Exporter) ExportDevice(device models.Device, batch DeviceBatch, receivedAt time.Time) {
	at := func(millis int64) time.Time { return batch.At(receivedAt, millis) }
	deviceAttrs := map[string]any{
		"device.id":   device.ID,
		"device.uid":  device.UID,
		"device.name": device.Name,
	}
	if device.Fleet != "" {
		deviceAttrs["device.fleet"] = device.Fleet
	}
	with := func(attrs map[string]any) []KeyValue {
		merged := make(map[string]any, len(attrs)+len(deviceAttrs))
		for k, v := range attrs {
			merged[k] = v
		}
		for k, v := range deviceAttrs {
			merged[k] = v
		}
		return Attrs(merged)
	}
	resource := Attrs(map[string]any{
		"service.name":    DeviceService,
		"service.version": device.FirmwareVersion,
		"device.id":       device.ID,
		"device.uid":      device.UID,
		"device.name":     device.Name,
		"device.fleet":    device.Fleet,
		"device.platform": device.Platform,
	})

	spans := make([]Span, 0, min(len(batch.Spans), MaxPerFrame))
	for _, s := range batch.Spans[:min(len(batch.Spans), MaxPerFrame)] {
		if !validID(traceID, s.TraceID) || !validID(spanID, s.SpanID) || s.Name == "" {
			continue
		}
		parent := s.ParentID
		if !validID(spanID, parent) {
			parent = ""
		}
		end := at(s.Start).Add(Duration(s.Start, s.End))
		status := Status{Message: s.Message}
		switch s.Status {
		case "ok":
			status.Code = 1
		case "error":
			status.Code = 2
		}
		spans = append(spans, Span{
			TraceID:           s.TraceID,
			SpanID:            s.SpanID,
			ParentSpanID:      parent,
			Name:              s.Name,
			Kind:              1,
			StartTimeUnixNano: nanos(at(s.Start)),
			EndTimeUnixNano:   nanos(end),
			Attributes:        with(s.Attrs),
			Status:            status,
		})
	}
	if len(spans) > 0 {
		e.Add(Traces, resource, deviceScope, spans, len(spans))
	}

	logs := make([]LogRecord, 0, min(len(batch.Logs), MaxPerFrame)+1)
	observed := nanos(receivedAt)
	for _, l := range batch.Logs[:min(len(batch.Logs), MaxPerFrame)] {
		number, text := severity(l.Level)
		body := l.Body
		record := LogRecord{
			TimeUnixNano:         nanos(at(l.Time)),
			ObservedTimeUnixNano: observed,
			SeverityNumber:       number,
			SeverityText:         text,
			Body:                 AnyValue{StringValue: &body},
			Attributes:           with(l.Attrs),
		}
		if validID(traceID, l.TraceID) && validID(spanID, l.SpanID) {
			record.TraceID, record.SpanID = l.TraceID, l.SpanID
		}
		logs = append(logs, record)
	}
	if d := batch.Dropped; d.Spans+d.Logs+d.Records > 0 {
		body := fmt.Sprintf("device dropped %d spans, %d logs, and %d records because its buffer was full", d.Spans, d.Logs, d.Records)
		logs = append(logs, LogRecord{
			TimeUnixNano:         observed,
			ObservedTimeUnixNano: observed,
			SeverityNumber:       13,
			SeverityText:         "WARN",
			Body:                 AnyValue{StringValue: &body},
			Attributes: with(map[string]any{
				"telemetry.dropped.spans":   d.Spans,
				"telemetry.dropped.logs":    d.Logs,
				"telemetry.dropped.records": d.Records,
			}),
		})
	}
	if len(logs) > 0 {
		e.Add(Logs, resource, deviceScope, logs, len(logs))
	}

	gauges := map[string]*Metric{}
	pointAttrs := with(nil)
	points := 0
	for _, r := range batch.Records {
		if !name.MatchString(r.Channel) {
			continue
		}
		t := nanos(at(r.Time))
		for field, value := range r.Fields {
			// A failed sensor read arrives as null; it is a gap, not a zero.
			if value == nil || !name.MatchString(field) || points >= MaxPerFrame*4 {
				continue
			}
			points++
			metricName := r.Channel + "." + field
			m, ok := gauges[metricName]
			if !ok {
				m = &Metric{Name: metricName}
				gauges[metricName] = m
			}
			m.Gauge.DataPoints = append(m.Gauge.DataPoints, DataPoint{TimeUnixNano: t, AsDouble: *value, Attributes: pointAttrs})
		}
	}
	if len(gauges) > 0 {
		metrics := make([]Metric, 0, len(gauges))
		for _, m := range gauges {
			metrics = append(metrics, *m)
		}
		sort.Slice(metrics, func(i, j int) bool { return metrics[i].Name < metrics[j].Name })
		e.Add(Metrics, resource, deviceScope, metrics, points)
	}
}
