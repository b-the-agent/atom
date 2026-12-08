package telemetry

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
)

// KeyValue and AnyValue are OTLP JSON attributes.
type KeyValue struct {
	Key   string   `json:"key"`
	Value AnyValue `json:"value"`
}

type AnyValue struct {
	StringValue *string  `json:"stringValue,omitempty"`
	BoolValue   *bool    `json:"boolValue,omitempty"`
	IntValue    *string  `json:"intValue,omitempty"`
	DoubleValue *float64 `json:"doubleValue,omitempty"`
}

func Value(v any) AnyValue {
	switch v := v.(type) {
	case string:
		return AnyValue{StringValue: &v}
	case bool:
		return AnyValue{BoolValue: &v}
	case int:
		return intValue(int64(v))
	case int64:
		return intValue(v)
	case uint64:
		if v <= math.MaxInt64 {
			return intValue(int64(v))
		}
		f := float64(v)
		return AnyValue{DoubleValue: &f}
	case float64:
		// JSON numbers from devices arrive as float64; whole ones read better as ints.
		if v == math.Trunc(v) && math.Abs(v) < 1<<53 {
			return intValue(int64(v))
		}
		return AnyValue{DoubleValue: &v}
	case float32:
		return Value(float64(v))
	case nil:
		s := ""
		return AnyValue{StringValue: &s}
	default:
		s := fmt.Sprint(v)
		return AnyValue{StringValue: &s}
	}
}

func intValue(i int64) AnyValue {
	s := strconv.FormatInt(i, 10)
	return AnyValue{IntValue: &s}
}

func Attr(key string, value any) KeyValue {
	return KeyValue{Key: key, Value: Value(value)}
}

// Attrs turns a map into attributes in key order, so equal maps encode equally.
func Attrs(m map[string]any) []KeyValue {
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	attrs := make([]KeyValue, 0, len(keys))
	for _, k := range keys {
		attrs = append(attrs, Attr(k, m[k]))
	}

	return attrs
}

func nanos(t time.Time) string {
	return strconv.FormatInt(t.UnixNano(), 10)
}

// Span, LogRecord, and Metric are the OTLP JSON shapes this package sends.
type Span struct {
	TraceID           string     `json:"traceId"`
	SpanID            string     `json:"spanId"`
	ParentSpanID      string     `json:"parentSpanId,omitempty"`
	Name              string     `json:"name"`
	Kind              int        `json:"kind"`
	StartTimeUnixNano string     `json:"startTimeUnixNano"`
	EndTimeUnixNano   string     `json:"endTimeUnixNano"`
	Attributes        []KeyValue `json:"attributes,omitempty"`
	Status            Status     `json:"status"`
}

type Status struct {
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

type LogRecord struct {
	TimeUnixNano         string     `json:"timeUnixNano"`
	ObservedTimeUnixNano string     `json:"observedTimeUnixNano"`
	SeverityNumber       int        `json:"severityNumber"`
	SeverityText         string     `json:"severityText"`
	Body                 AnyValue   `json:"body"`
	Attributes           []KeyValue `json:"attributes,omitempty"`
	TraceID              string     `json:"traceId,omitempty"`
	SpanID               string     `json:"spanId,omitempty"`
}

type Metric struct {
	Name  string `json:"name"`
	Unit  string `json:"unit,omitempty"`
	Gauge Gauge  `json:"gauge"`
}

type Gauge struct {
	DataPoints []DataPoint `json:"dataPoints"`
}

type DataPoint struct {
	TimeUnixNano string     `json:"timeUnixNano"`
	AsDouble     float64    `json:"asDouble"`
	Attributes   []KeyValue `json:"attributes,omitempty"`
}

// Severity numbers from the OpenTelemetry log data model.
func severity(level string) (int, string) {
	switch level {
	case "trace":
		return 1, "TRACE"
	case "debug":
		return 5, "DEBUG"
	case "warn", "warning":
		return 13, "WARN"
	case "error":
		return 17, "ERROR"
	case "fatal":
		return 21, "FATAL"
	default:
		return 9, "INFO"
	}
}
