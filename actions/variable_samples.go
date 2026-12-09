package actions

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const (
	variableSampleRetention = 7 * 24 * time.Hour
	// A sensor can report every second; a chart over a week needs far less.
	variableSampleInterval = 10 * time.Second
)

var (
	lastSamplesMu   sync.Mutex
	lastSamples     = map[sampleKey]time.Time{}
	lastSamplePrune atomic.Int64
)

type sampleKey struct {
	deviceID int64
	key      string
}

// sampleValue is a variable's value as a chart point: numbers as they are,
// on/off as 1 or 0. Text has no point.
func sampleValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// recordVariableSample keeps a changed value for charts. On/off changes are
// always kept; numbers at most once per variableSampleInterval, which relies on
// Atom running one server process.
func recordVariableSample(ctx context.Context, deviceID int64, key string, value any) {
	v, ok := sampleValue(value)
	if !ok {
		return
	}
	now := date.Now(ctx)
	id := sampleKey{deviceID, key}

	lastSamplesMu.Lock()
	last, seen := lastSamples[id]
	_, isBool := value.(bool)
	if seen && !isBool && now.Sub(last) < variableSampleInterval {
		lastSamplesMu.Unlock()
		return
	}
	lastSamples[id] = now
	lastSamplesMu.Unlock()

	_ = model.Create(ctx, &models.VariableSample{DeviceID: deviceID, Key: key, Value: v, SampledAt: now})
	pruneVariableSamples(ctx, now)
}

func pruneVariableSamples(ctx context.Context, now time.Time) {
	last := lastSamplePrune.Load()
	if now.Sub(time.Unix(0, last)) < time.Minute || !lastSamplePrune.CompareAndSwap(last, now.UnixNano()) {
		return
	}
	_, _ = model.Query[models.VariableSample]().WhereLt("sampled_at", now.Add(-variableSampleRetention)).Delete(ctx)
}

// VariableHistory is a variable's chart: the average of each of 60 buckets
// that had samples, ending at now, led by the value it held when the window began.
type VariableHistory struct {
	Key    string           `json:"key"`
	From   int64            `json:"from"`
	Step   int64            `json:"step"`
	Points []TelemetryPoint `json:"points"`
}

const sampleMillis = "(julianday(sampled_at) - 2440587.5) * 86400000.0"

func ReadVariableHistory(ctx context.Context, deviceID int64, key string, window time.Duration, now time.Time) (VariableHistory, error) {
	step := window / telemetryBuckets
	from := now.Truncate(step).Add(step - window)
	out := VariableHistory{Key: key, From: from.UnixMilli(), Step: step.Milliseconds(), Points: []TelemetryPoint{}}

	type bucketRow struct {
		Bucket  int
		Average float64
	}
	rows, err := db.Select[bucketRow](ctx, `
		select cast((`+sampleMillis+` - ?) / ? as integer) as bucket, avg(value) as average
		from variable_samples
		where device_id = ? and key = ? and sampled_at >= ?
		group by bucket
		order by bucket`,
		from.UnixMilli(), step.Milliseconds(), deviceID, key, from)
	if err != nil {
		return out, err
	}
	// Samples record changes, so the value at the window's start is the last
	// one before it. It opens the chart unless a sample already fills that bucket.
	before, err := db.Select[struct{ Value float64 }](ctx, `
		select value from variable_samples
		where device_id = ? and key = ? and sampled_at < ?
		order by sampled_at desc limit 1`,
		deviceID, key, from)
	if err != nil {
		return out, err
	}
	if len(before) == 1 && (len(rows) == 0 || rows[0].Bucket > 0) {
		out.Points = append(out.Points, TelemetryPoint{T: from.UnixMilli(), V: before[0].Value})
	}
	for _, b := range rows {
		i := min(telemetryBuckets-1, max(0, b.Bucket))
		out.Points = append(out.Points, TelemetryPoint{T: from.Add(time.Duration(i) * step).UnixMilli(), V: b.Average})
	}

	return out, nil
}
