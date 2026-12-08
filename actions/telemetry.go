package actions

import (
	"context"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/telemetry"
)

// Logs and spans stay a week; readings arrive several times a second while
// scope() watches busy pins, so they stay a day.
const (
	deviceLogRetention     = 7 * 24 * time.Hour
	deviceReadingRetention = 24 * time.Hour
)

// RecordDeviceTelemetry keeps a device's telemetry frame for its device page.
// It accepts what the OTLP export accepts.
func RecordDeviceTelemetry(ctx context.Context, device models.Device, batch telemetry.DeviceBatch, receivedAt time.Time) error {
	at := func(millis int64) time.Time { return batch.At(receivedAt, millis) }

	var spans []models.DeviceSpan
	for _, s := range batch.Spans[:min(len(batch.Spans), telemetry.MaxPerFrame)] {
		if !telemetry.ValidTraceID(s.TraceID) || !telemetry.ValidSpanID(s.SpanID) || s.Name == "" {
			continue
		}
		parent := s.ParentID
		if !telemetry.ValidSpanID(parent) {
			parent = ""
		}
		spans = append(spans, models.DeviceSpan{
			DeviceID:   device.ID,
			TraceID:    s.TraceID,
			SpanID:     s.SpanID,
			ParentID:   parent,
			Name:       truncate(s.Name, 255),
			StartedAt:  at(s.Start),
			DurationMs: float64(telemetry.Duration(s.Start, s.End).Microseconds()) / 1000,
			Status:     truncate(s.Status, 8),
			Message:    s.Message,
			Attrs:      db.JSON[map[string]any]{V: s.Attrs},
		})
	}

	var logs []models.DeviceLog
	for _, l := range batch.Logs[:min(len(batch.Logs), telemetry.MaxPerFrame)] {
		log := models.DeviceLog{
			DeviceID: device.ID,
			LoggedAt: at(l.Time),
			Level:    truncate(strings.ToLower(l.Level), 8),
			Body:     l.Body,
			Attrs:    db.JSON[map[string]any]{V: l.Attrs},
		}
		if telemetry.ValidTraceID(l.TraceID) && telemetry.ValidSpanID(l.SpanID) {
			log.TraceID, log.SpanID = l.TraceID, l.SpanID
		}
		logs = append(logs, log)
	}

	var readings []models.DeviceReading
	for _, r := range batch.Records[:min(len(batch.Records), telemetry.MaxPerFrame)] {
		if !telemetry.ValidName(r.Channel) {
			continue
		}
		fields := map[string]float64{}
		for field, value := range r.Fields {
			// A failed sensor read arrives as null; it is a gap, not a zero.
			if value != nil && telemetry.ValidName(field) {
				fields[field] = *value
			}
		}
		if len(fields) > 0 {
			readings = append(readings, models.DeviceReading{
				DeviceID: device.ID,
				ReadAt:   at(r.Time),
				Channel:  r.Channel,
				Fields:   db.JSON[map[string]float64]{V: fields},
			})
		}
	}

	err := db.Transaction(ctx, func(ctx context.Context) error {
		if len(spans) > 0 {
			if err := model.InsertMany(ctx, spans); err != nil {
				return err
			}
		}
		if len(logs) > 0 {
			if err := model.InsertMany(ctx, logs); err != nil {
				return err
			}
		}
		if len(readings) > 0 {
			if err := model.InsertMany(ctx, readings); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}
	return pruneDeviceTelemetry(ctx, receivedAt)
}

var lastTelemetryPrune atomic.Int64

// pruneDeviceTelemetry drops every device's telemetry that has aged out, at
// most once a minute, so a device that went quiet does not keep its rows.
func pruneDeviceTelemetry(ctx context.Context, now time.Time) error {
	last := lastTelemetryPrune.Load()
	if now.Sub(time.Unix(0, last)) < time.Minute || !lastTelemetryPrune.CompareAndSwap(last, now.UnixNano()) {
		return nil
	}
	if _, err := model.Query[models.DeviceSpan]().WhereLt("started_at", now.Add(-deviceLogRetention)).Delete(ctx); err != nil {
		return err
	}
	if _, err := model.Query[models.DeviceLog]().WhereLt("logged_at", now.Add(-deviceLogRetention)).Delete(ctx); err != nil {
		return err
	}
	_, err := model.Query[models.DeviceReading]().WhereLt("read_at", now.Add(-deviceReadingRetention)).Delete(ctx)
	return err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// TelemetryPoint is the average of a field over one of a chart's 60 buckets.
// T and the times below are Unix milliseconds, which the browser reads directly.
type TelemetryPoint struct {
	T int64   `json:"t"`
	V float64 `json:"v"`
}

type TelemetryChannel struct {
	Name   string           `json:"name"`
	Latest *TelemetryLatest `json:"latest"`
	Points []TelemetryPoint `json:"points"`
}

type TelemetryLatest struct {
	Value float64 `json:"value"`
	Time  int64   `json:"time"`
}

type DeviceTelemetry struct {
	From     int64               `json:"from"`
	Step     int64               `json:"step"`
	Channels []TelemetryChannel  `json:"channels"`
	Spans    []models.DeviceSpan `json:"spans"`
	Logs     []models.DeviceLog  `json:"logs"`
}

const telemetryBuckets = 60

// readingMillis is a reading's time as Unix milliseconds in SQLite.
const readingMillis = "(julianday(r.read_at) - 2440587.5) * 86400000.0"

// ReadDeviceTelemetry returns the device's charts for the window ending at
// now, plus its newest spans and logs. SQLite averages the readings into the
// chart's buckets, since scope() can report a dozen rows a second.
func ReadDeviceTelemetry(ctx context.Context, deviceID int64, window time.Duration, now time.Time) (DeviceTelemetry, error) {
	step := window / telemetryBuckets
	// The last bucket is the one now falls in, so the newest readings stay on their own.
	from := now.Truncate(step).Add(step - window)
	out := DeviceTelemetry{From: from.UnixMilli(), Step: step.Milliseconds(), Channels: []TelemetryChannel{}}

	// With one max() in the select, SQLite takes the bare value from the row
	// holding the max, so each bucket also carries its newest reading.
	type bucketRow struct {
		Name    string
		Bucket  int
		Average float64
		Value   float64
		Time    float64
	}
	buckets, err := db.Select[bucketRow](ctx, `
		select r.channel || '.' || j.key as name,
			cast((`+readingMillis+` - ?) / ? as integer) as bucket,
			avg(j.value) as average,
			j.value as value,
			max(`+readingMillis+`) as time
		from device_readings r, json_each(r.fields) j
		where r.device_id = ? and r.read_at >= ?
		group by name, bucket
		order by name, bucket`,
		from.UnixMilli(), step.Milliseconds(), deviceID, from)
	if err != nil {
		return out, err
	}

	for _, b := range buckets {
		if len(out.Channels) == 0 || out.Channels[len(out.Channels)-1].Name != b.Name {
			out.Channels = append(out.Channels, TelemetryChannel{Name: b.Name})
		}
		channel := &out.Channels[len(out.Channels)-1]
		i := min(telemetryBuckets-1, max(0, b.Bucket))
		channel.Points = append(channel.Points, TelemetryPoint{T: from.Add(time.Duration(i) * step).UnixMilli(), V: b.Average})
		channel.Latest = &TelemetryLatest{Value: b.Value, Time: int64(math.Round(b.Time))}
	}

	if out.Spans, err = model.Query[models.DeviceSpan]().
		WhereEq("device_id", deviceID).
		OrderByDesc("started_at").
		OrderByDesc("id").
		Limit(100).
		Get(ctx); err != nil {
		return out, err
	}
	out.Logs, err = model.Query[models.DeviceLog]().
		WhereEq("device_id", deviceID).
		OrderByDesc("logged_at").
		OrderByDesc("id").
		Limit(200).
		Get(ctx)
	return out, err
}
