package telemetry

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/trace"
)

const serverScope = "atom.server"

// LogHandler exports the server's log lines at info and above as OTLP log
// records, linked to the span they were written in.
type LogHandler struct {
	exporter *Exporter
	resource []KeyValue
	attrs    []KeyValue
	group    string
}

func NewLogHandler(exporter *Exporter, service string) *LogHandler {
	return &LogHandler{exporter: exporter, resource: []KeyValue{Attr("service.name", service)}}
}

func (h *LogHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelInfo && h.exporter.Enabled(Logs)
}

func (h *LogHandler) Handle(ctx context.Context, r slog.Record) error {
	attrs := append([]KeyValue(nil), h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		attrs = appendAttr(attrs, h.group, a)
		return true
	})

	number, text := severity(levelName(r.Level))
	body := r.Message
	now := time.Now()
	if r.Time.IsZero() {
		r.Time = now
	}
	record := LogRecord{
		TimeUnixNano:         nanos(r.Time),
		ObservedTimeUnixNano: nanos(now),
		SeverityNumber:       number,
		SeverityText:         text,
		Body:                 AnyValue{StringValue: &body},
		Attributes:           attrs,
	}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		record.TraceID, record.SpanID = sc.TraceID().String(), sc.SpanID().String()
	}
	h.exporter.Add(Logs, h.resource, serverScope, []LogRecord{record}, 1)

	return nil
}

func (h *LogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	next.attrs = append([]KeyValue(nil), h.attrs...)
	for _, a := range attrs {
		next.attrs = appendAttr(next.attrs, h.group, a)
	}

	return &next
}

func (h *LogHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := *h
	next.group = join(h.group, name)

	return &next
}

func appendAttr(attrs []KeyValue, group string, a slog.Attr) []KeyValue {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return attrs
	}
	if a.Value.Kind() == slog.KindGroup {
		for _, inner := range a.Value.Group() {
			attrs = appendAttr(attrs, join(group, a.Key), inner)
		}
		return attrs
	}

	return append(attrs, Attr(join(group, a.Key), a.Value.Any()))
}

func join(group, key string) string {
	if group == "" {
		return key
	}
	if key == "" {
		return group
	}

	return group + "." + key
}

func levelName(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return "error"
	case level >= slog.LevelWarn:
		return "warn"
	case level >= slog.LevelInfo:
		return "info"
	default:
		return "debug"
	}
}
