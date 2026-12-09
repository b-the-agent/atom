package actions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
)

var (
	ErrRolloutNotWaiting  = errors.New("rollout is not waiting for a continue")
	ErrRolloutFinished    = errors.New("rollout already finished")
	ErrRolloutInvalidSpec = errors.New("invalid rollout")
)

// rolloutMu serializes evaluation with continue and abort. Atom runs one
// server process against SQLite, so a process lock is enough.
var rolloutMu sync.Mutex

const defaultInstallTimeout = 24 * time.Hour

// WaveSpec is one wave as a caller describes it when creating a rollout.
type WaveSpec struct {
	Name           string   `json:"name"`
	Tag            string   `json:"tag"`
	Devices        []string `json:"devices"`
	Rest           bool     `json:"rest"`
	Checks         []string `json:"checks"`
	Soak           string   `json:"soak"`
	MinDevices     int      `json:"min_devices"`
	MaxFailures    int      `json:"max_failures"`
	InstallTimeout string   `json:"install_timeout"`
}

type check struct {
	raw    string
	kind   string // came_back, stayed_up, no_crash_reboots, manual, metric, reading, call
	metric string // error_logs, failed_spans; channel.field for reading; function name for call
	op     string
	value  float64
	// baseline compares a metric with the same devices' rate before the update.
	baseline bool
}

var checkExpr = regexp.MustCompile(`^([a-z_]+(?::[A-Za-z0-9_.\-]+)?)\s*(==|!=|<=|>=|<|>)\s*(\S+)$`)

func parseCheck(raw string) (check, error) {
	s := strings.TrimSpace(raw)
	switch s {
	case "came_back", "stayed_up", "no_crash_reboots", "manual":
		return check{raw: s, kind: s}, nil
	}

	m := checkExpr.FindStringSubmatch(s)
	if m == nil {
		return check{}, fmt.Errorf("check %q: use came_back, stayed_up, no_crash_reboots, manual, or an expression such as \"error_logs <= baseline\"", raw)
	}
	c := check{raw: s, op: m[2]}
	subject := m[1]
	switch {
	case subject == "error_logs" || subject == "failed_spans":
		c.kind, c.metric = "metric", subject
	case strings.HasPrefix(subject, "reading:") && strings.Contains(subject, "."):
		c.kind, c.metric = "reading", strings.TrimPrefix(subject, "reading:")
	case strings.HasPrefix(subject, "call:") && len(subject) > len("call:"):
		c.kind, c.metric = "call", strings.TrimPrefix(subject, "call:")
	default:
		return check{}, fmt.Errorf("check %q: unknown subject %q; use error_logs, failed_spans, reading:<channel>.<field>, or call:<function>", raw, subject)
	}

	if m[3] == "baseline" {
		if c.kind != "metric" {
			return check{}, fmt.Errorf("check %q: only error_logs and failed_spans compare with baseline", raw)
		}
		c.baseline = true
		return c, nil
	}
	v, err := strconv.ParseFloat(m[3], 64)
	if err != nil {
		return check{}, fmt.Errorf("check %q: %q is not a number", raw, m[3])
	}
	c.value = v
	return c, nil
}

func compare(a float64, op string, b float64) bool {
	switch op {
	case "==":
		return a == b
	case "!=":
		return a != b
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	}
	return false
}

// ValidateWaves checks a rollout's waves and returns them as rows to store.
func ValidateWaves(specs []WaveSpec) ([]models.RolloutWave, error) {
	if len(specs) == 0 {
		return nil, fmt.Errorf("%w: add at least one wave", ErrRolloutInvalidSpec)
	}

	waves := make([]models.RolloutWave, 0, len(specs))
	for i, spec := range specs {
		n := i + 1
		selectors := 0
		if spec.Tag != "" {
			selectors++
		}
		if len(spec.Devices) > 0 {
			selectors++
		}
		if spec.Rest {
			selectors++
		}
		if selectors != 1 {
			return nil, fmt.Errorf("%w: wave %d needs exactly one of tag, devices, or rest", ErrRolloutInvalidSpec, n)
		}
		if spec.Rest && i != len(specs)-1 {
			return nil, fmt.Errorf("%w: only the last wave can be rest", ErrRolloutInvalidSpec)
		}

		checks := make([]string, 0, len(spec.Checks))
		for _, raw := range spec.Checks {
			c, err := parseCheck(raw)
			if err != nil {
				return nil, fmt.Errorf("%w: wave %d: %v", ErrRolloutInvalidSpec, n, err)
			}
			if !slices.Contains(checks, c.raw) {
				checks = append(checks, c.raw)
			}
		}

		soak, err := parseDuration(spec.Soak, 0)
		if err != nil {
			return nil, fmt.Errorf("%w: wave %d soak: %v", ErrRolloutInvalidSpec, n, err)
		}
		timeout, err := parseDuration(spec.InstallTimeout, defaultInstallTimeout)
		if err != nil {
			return nil, fmt.Errorf("%w: wave %d install_timeout: %v", ErrRolloutInvalidSpec, n, err)
		}
		if spec.MinDevices < 0 || spec.MaxFailures < 0 {
			return nil, fmt.Errorf("%w: wave %d: min_devices and max_failures can't be negative", ErrRolloutInvalidSpec, n)
		}

		name := strings.TrimSpace(spec.Name)
		if name == "" {
			switch {
			case spec.Tag != "":
				name = "tag " + spec.Tag
			case spec.Rest:
				name = "rest of fleet"
			default:
				name = strings.Join(spec.Devices, ", ")
			}
		}

		waves = append(waves, models.RolloutWave{
			Position:              i,
			Name:                  name,
			Tag:                   spec.Tag,
			Devices:               db.NewJSON(nonNil(spec.Devices)),
			Rest:                  spec.Rest,
			Checks:                db.NewJSON(checks),
			SoakSeconds:           int(soak / time.Second),
			MinDevices:            spec.MinDevices,
			MaxFailures:           spec.MaxFailures,
			InstallTimeoutSeconds: int(timeout / time.Second),
			Status:                models.WaveStatusPending,
			MemberIDs:             db.NewJSON([]int64{}),
			Results:               db.NewJSON([]models.CheckResult{}),
		})
	}

	return waves, nil
}

func parseDuration(s string, fallback time.Duration) (time.Duration, error) {
	if s == "" {
		return fallback, nil
	}
	if strings.HasSuffix(s, "d") {
		days, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || days < 0 {
			return 0, fmt.Errorf("%q is not a duration", s)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%q is not a duration such as 30m, 2h, or 1d", s)
	}
	return d, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func generateRolloutUID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate rollout uid: %w", err)
	}
	return "rol_" + hex.EncodeToString(b[:]), nil
}

// CreateRollout stores a rollout and starts its first wave.
func CreateRollout(ctx context.Context, teamID int64, release models.FirmwareRelease, fleet string, waves []models.RolloutWave, createdBy string) (models.Rollout, error) {
	uid, err := generateRolloutUID()
	if err != nil {
		return models.Rollout{}, err
	}

	rollout := models.Rollout{
		TeamID:    teamID,
		UID:       uid,
		ReleaseID: release.ID,
		Fleet:     fleet,
		Status:    models.RolloutStatusRunning,
		CreatedBy: createdBy,
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &rollout); err != nil {
			return fmt.Errorf("create rollout: %w", err)
		}
		for i := range waves {
			waves[i].RolloutID = rollout.ID
		}
		if err := model.CreateMany(ctx, waves); err != nil {
			return fmt.Errorf("create rollout waves: %w", err)
		}
		return nil
	})
	if err != nil {
		return models.Rollout{}, err
	}

	if err := EvaluateRollout(ctx, rollout.ID); err != nil {
		return models.Rollout{}, err
	}

	return LoadRollout(ctx, rollout.ID)
}

// LoadRollout returns a rollout with its waves, their devices, and their
// latest check results.
func LoadRollout(ctx context.Context, id int64) (models.Rollout, error) {
	rollout, err := model.Find[models.Rollout](ctx, id)
	if err != nil {
		return models.Rollout{}, err
	}
	if rel, err := model.Find[models.FirmwareRelease](ctx, rollout.ReleaseID); err == nil {
		rollout.ReleaseVersion = rel.Version
	}

	waves, err := model.Query[models.RolloutWave]().WhereEq("rollout_id", id).OrderBy("position").Get(ctx)
	if err != nil {
		return models.Rollout{}, fmt.Errorf("load rollout waves: %w", err)
	}
	for i := range waves {
		members, _, err := waveMembers(ctx, waves[i], rollout.ReleaseVersion)
		if err != nil {
			return models.Rollout{}, err
		}
		waves[i].Members = members
	}
	rollout.Waves = waves

	return rollout, nil
}

func waveMembers(ctx context.Context, wave models.RolloutWave, version string) ([]models.WaveMember, map[int64]models.OTADeployment, error) {
	ids := wave.MemberIDs.V
	members := make([]models.WaveMember, 0, len(ids))
	deps := map[int64]models.OTADeployment{}
	if len(ids) == 0 {
		return members, deps, nil
	}

	devices, err := model.Query[models.Device]().WhereIn("id", ids).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("load wave devices: %w", err)
	}
	rows, err := model.Query[models.OTADeployment]().WhereEq("rollout_wave_id", wave.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("load wave deployments: %w", err)
	}
	for _, dep := range rows {
		deps[dep.DeviceID] = dep
	}

	for _, d := range devices {
		m := models.WaveMember{
			DeviceID:        d.ID,
			Name:            d.Name,
			Online:          d.Online,
			FirmwareVersion: d.FirmwareVersion,
		}
		if dep, ok := deps[d.ID]; ok {
			m.DeploymentID = dep.ID
			m.Status = dep.Status
			m.Error = dep.ErrorMessage
			updated := dep.UpdatedAt
			m.UpdatedAt = &updated
		} else if d.FirmwareVersion == version {
			m.Status = "already_installed"
		} else {
			m.Status = "not_offered"
		}
		members = append(members, m)
	}

	return members, deps, nil
}

// EvaluateRollout moves a running rollout forward as far as its checks allow.
func EvaluateRollout(ctx context.Context, id int64) error {
	rolloutMu.Lock()
	defer rolloutMu.Unlock()

	return evaluate(ctx, id)
}

// EvaluateRollouts evaluates every running rollout. A tick calls it.
func EvaluateRollouts(ctx context.Context) error {
	rollouts, err := model.Query[models.Rollout]().WhereEq("status", models.RolloutStatusRunning).Get(ctx)
	if err != nil {
		return fmt.Errorf("load running rollouts: %w", err)
	}

	var errs []error
	for _, r := range rollouts {
		if err := EvaluateRollout(ctx, r.ID); err != nil {
			errs = append(errs, fmt.Errorf("rollout %s: %w", r.UID, err))
		}
	}
	return errors.Join(errs...)
}

func evaluate(ctx context.Context, id int64) error {
	rollout, err := model.Find[models.Rollout](ctx, id)
	if err != nil {
		return err
	}
	release, err := model.Find[models.FirmwareRelease](ctx, rollout.ReleaseID)
	if err != nil {
		return err
	}
	waves, err := model.Query[models.RolloutWave]().WhereEq("rollout_id", id).OrderBy("position").Get(ctx)
	if err != nil {
		return fmt.Errorf("load rollout waves: %w", err)
	}

	for rollout.Status == models.RolloutStatusRunning {
		if rollout.CurrentWave >= len(waves) {
			return finishRollout(ctx, &rollout, models.RolloutStatusCompleted, "")
		}
		wave := &waves[rollout.CurrentWave]

		passed, err := stepWave(ctx, &rollout, wave, waves[:rollout.CurrentWave], release)
		if err != nil || !passed {
			return err
		}
		if err := model.Update(ctx, &rollout, db.Values{"current_wave": rollout.CurrentWave + 1}); err != nil {
			return err
		}
	}

	return nil
}

// stepWave advances one wave and reports whether it passed.
func stepWave(ctx context.Context, rollout *models.Rollout, wave *models.RolloutWave, earlier []models.RolloutWave, release models.FirmwareRelease) (bool, error) {
	now := date.Now(ctx)

	if wave.Status == models.WaveStatusPending {
		if err := startWave(ctx, rollout, wave, earlier, release); err != nil {
			return false, err
		}
		switch wave.Status {
		case models.WaveStatusPassed:
			return true, nil
		case models.WaveStatusFailed:
			return false, nil
		}
	}

	checks := make([]check, 0, len(wave.Checks.V))
	manual := false
	for _, raw := range wave.Checks.V {
		c, err := parseCheck(raw)
		if err != nil {
			return false, err
		}
		if c.kind == "manual" {
			manual = true
			continue
		}
		checks = append(checks, c)
	}

	members, deps, err := waveMembers(ctx, *wave, release.Version)
	if err != nil {
		return false, err
	}
	devices, err := model.Query[models.Device]().WhereIn("id", wave.MemberIDs.V).Get(ctx)
	if err != nil {
		return false, err
	}
	deviceByID := make(map[int64]models.Device, len(devices))
	for _, d := range devices {
		deviceByID[d.ID] = d
	}

	results := []models.CheckResult{}
	installed := []models.Device{}
	failed := []models.WaveMember{}
	for _, m := range members {
		switch m.Status {
		case models.OTAStatusSucceeded, "already_installed":
			installed = append(installed, deviceByID[m.DeviceID])
		case models.OTAStatusFailed:
			failed = append(failed, m)
		}
	}

	install := models.CheckResult{
		Check:  "install",
		Status: "pending",
		Detail: fmt.Sprintf("%d of %d installed, %d needed", len(installed), len(members), wave.MinDevices),
	}
	if len(failed) > wave.MaxFailures {
		install.Status = "failed"
		install.Detail = fmt.Sprintf("%d of %d installs failed, %d allowed: %s", len(failed), len(members), wave.MaxFailures, failed[0].Error)
		install.Device = failed[0].Name
		return false, failWave(ctx, rollout, wave, append(results, install))
	}

	if wave.Status == models.WaveStatusInstalling {
		needed := max(min(wave.MinDevices, len(members)-len(failed)), 1)
		if len(installed) < needed {
			if wave.StartedAt != nil && wave.InstallTimeoutSeconds > 0 &&
				now.After(wave.StartedAt.Add(time.Duration(wave.InstallTimeoutSeconds)*time.Second)) {
				install.Status = "failed"
				install.Detail = fmt.Sprintf("only %d of %d needed devices installed within %s", len(installed), wave.MinDevices, time.Duration(wave.InstallTimeoutSeconds)*time.Second)
				return false, failWave(ctx, rollout, wave, append(results, install))
			}
			return false, saveResults(ctx, wave, append(results, install), pendingResults(wave.Checks.V))
		}
		wave.Status = models.WaveStatusSoaking
		wave.SoakStartedAt = &now
	}

	if wave.Status != models.WaveStatusSoaking {
		return false, nil
	}

	install.Status = "passed"
	results = append(results, install)

	soakEnd := wave.SoakStartedAt.Add(time.Duration(wave.SoakSeconds) * time.Second)
	soaked := !now.Before(soakEnd)
	for _, c := range checks {
		var res models.CheckResult
		switch c.kind {
		case "came_back", "stayed_up", "no_crash_reboots":
			res = checkDevices(c, installed, deps, release.Version, *wave.StartedAt)
		default:
			if !soaked {
				res = models.CheckResult{Check: c.raw, Status: "pending", Detail: "runs when the soak ends at " + soakEnd.UTC().Format(time.RFC3339)}
			} else {
				res = checkTelemetry(ctx, c, installed, deps, *wave.SoakStartedAt, now)
			}
		}
		results = append(results, res)
		if res.Status == "failed" {
			return false, failWave(ctx, rollout, wave, results)
		}
	}

	if !soaked {
		if manual {
			results = append(results, models.CheckResult{Check: "manual", Status: "pending", Detail: "waits after the soak"})
		}
		return false, saveResults(ctx, wave, results, nil)
	}

	if manual {
		results = append(results, models.CheckResult{Check: "manual", Status: "pending", Detail: "waiting for continue"})
		wave.Status = models.WaveStatusWaiting
		if err := saveResults(ctx, wave, results, nil); err != nil {
			return false, err
		}
		if err := model.Update(ctx, rollout, db.Values{"status": models.RolloutStatusWaiting}); err != nil {
			return false, err
		}
		publishRolloutEvent(ctx, *rollout, "rollout/waiting", wave, "")
		return false, nil
	}

	wave.Status = models.WaveStatusPassed
	wave.FinishedAt = &now
	return true, saveResults(ctx, wave, results, nil)
}

func pendingResults(checks []string) []models.CheckResult {
	out := make([]models.CheckResult, 0, len(checks))
	for _, c := range checks {
		out = append(out, models.CheckResult{Check: c, Status: "pending"})
	}
	return out
}

func saveResults(ctx context.Context, wave *models.RolloutWave, results, more []models.CheckResult) error {
	wave.Results = db.NewJSON(append(results, more...))
	return model.Save(ctx, wave)
}

func startWave(ctx context.Context, rollout *models.Rollout, wave *models.RolloutWave, earlier []models.RolloutWave, release models.FirmwareRelease) error {
	devices, err := model.Query[models.Device]().
		WhereEq("team_id", rollout.TeamID).
		WhereEq("fleet", rollout.Fleet).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return fmt.Errorf("load fleet devices: %w", err)
	}

	taken := map[int64]bool{}
	for _, w := range earlier {
		for _, id := range w.MemberIDs.V {
			taken[id] = true
		}
	}

	bus := services.From(ctx).Bus
	members := []models.Device{}
	for _, d := range devices {
		// Development and locked devices keep their firmware, as with fleet releases...
		if taken[d.ID] || d.Development || d.LockedReleaseID != nil || !d.Approved() || !platformMatches(d.Platform, release.Platform) {
			continue
		}
		switch {
		case wave.Rest:
		case wave.Tag != "":
			if !slices.Contains(d.DecodeTags(), wave.Tag) {
				continue
			}
		default:
			if !slices.Contains(wave.Devices.V, d.Name) && !slices.Contains(wave.Devices.V, d.UID) {
				continue
			}
		}
		members = append(members, d)
	}

	now := date.Now(ctx)
	wave.StartedAt = &now
	ids := make([]int64, 0, len(members))
	ready := 0
	for _, d := range members {
		ids = append(ids, d.ID)
		if d.FirmwareVersion == release.Version || d.Online || bus.IsDeviceOnline(d.ID) {
			ready++
		}
	}
	wave.MemberIDs = db.NewJSON(ids)
	if wave.MinDevices == 0 {
		wave.MinDevices = max(ready, 1)
	}
	wave.MinDevices = min(wave.MinDevices, len(members))

	if len(members) == 0 && !wave.Rest && len(wave.Checks.V) > 0 {
		wave.Status = models.WaveStatusFailed
		wave.FinishedAt = &now
		return failWave(ctx, rollout, wave, []models.CheckResult{{
			Check: "install", Status: "failed",
			Detail: "no device in fleet " + rollout.Fleet + " matched this wave; check the tag or device names",
		}})
	}
	if len(members) == 0 || len(wave.Checks.V) == 0 {
		detail := "no checks"
		if len(members) == 0 {
			detail = "no devices left in the fleet"
		}
		wave.Status = models.WaveStatusPassed
		wave.FinishedAt = &now
		wave.Results = db.NewJSON([]models.CheckResult{{Check: "install", Status: "passed", Detail: detail}})
	} else {
		wave.Status = models.WaveStatusInstalling
	}
	if err := model.Save(ctx, wave); err != nil {
		return err
	}

	for _, d := range members {
		if d.FirmwareVersion == release.Version {
			continue
		}
		if _, _, err := CreateOTADeployment(ctx, d, release, false, &wave.ID); err != nil {
			return err
		}
	}

	publishRolloutEvent(ctx, *rollout, "rollout/wave", wave, "")
	return nil
}

// platformMatches keeps a release off devices built for another chip. Devices
// that never reported a platform take any release, as fleet deploys do.
func platformMatches(device, release string) bool {
	if device == "" || device == "generic" || release == "" || release == "generic" {
		return true
	}
	return strings.EqualFold(device, release)
}

var crashResets = []string{"panic", "interrupt_watchdog", "task_watchdog", "watchdog", "brownout"}

// crashedSince reports a crash reset from a boot after since. The device
// repeats its last reset reason on every reconnect, so the boot time comes
// from the uptime in the same info report, not from when the report arrived.
func crashedSince(d models.Device, since time.Time) (string, bool) {
	info := d.DecodeInfo()
	reason, _ := info["reset_reason"].(string)
	if !slices.Contains(crashResets, reason) || d.InfoUpdatedAt == nil {
		return "", false
	}
	uptime, ok := toFloat(info["uptime_s"])
	if !ok {
		return "", false
	}
	bootedAt := d.InfoUpdatedAt.Add(-time.Duration(uptime * float64(time.Second)))
	return reason, bootedAt.After(since)
}

func checkDevices(c check, installed []models.Device, deps map[int64]models.OTADeployment, version string, waveStart time.Time) models.CheckResult {
	for _, d := range installed {
		switch c.kind {
		case "came_back":
			if d.FirmwareVersion != version {
				return models.CheckResult{Check: c.raw, Status: "failed", Device: d.Name, Detail: fmt.Sprintf("runs %s, not %s", d.FirmwareVersion, version)}
			}
		case "stayed_up":
			if !d.Online {
				return models.CheckResult{Check: c.raw, Status: "failed", Device: d.Name, Detail: "went offline during the soak"}
			}
		case "no_crash_reboots":
			since := waveStart
			if dep, ok := deps[d.ID]; ok && dep.CompletedAt != nil {
				since = *dep.CompletedAt
			}
			if reason, ok := crashedSince(d, since); ok {
				return models.CheckResult{Check: c.raw, Status: "failed", Device: d.Name, Detail: "rebooted after a " + reason}
			}
		}
	}
	return models.CheckResult{Check: c.raw, Status: "passed", Detail: devicesPassed(len(installed))}
}

func checkTelemetry(ctx context.Context, c check, installed []models.Device, deps map[int64]models.OTADeployment, soakStart, now time.Time) models.CheckResult {
	judged := 0
	for _, d := range installed {
		since := soakStart
		before := soakStart
		dep, updated := deps[d.ID]
		if updated {
			if dep.CompletedAt != nil {
				since = *dep.CompletedAt
			}
			if dep.StartedAt != nil {
				before = *dep.StartedAt
			} else {
				before = dep.CreatedAt
			}
		}
		// A device that installed after the soak started hasn't run the new
		// firmware long enough to judge; one that was already on it has no
		// before to compare with.
		if since.After(soakStart) || (c.baseline && !updated) {
			continue
		}
		judged++

		var (
			ok     bool
			detail string
			err    error
		)
		switch c.kind {
		case "metric":
			ok, detail, err = checkMetric(ctx, c, d, since, now, before)
		case "reading":
			ok, detail, err = checkReading(ctx, c, d, since, now)
		case "call":
			ok, detail, err = checkCall(ctx, c, d)
		}
		if err != nil {
			return models.CheckResult{Check: c.raw, Status: "failed", Device: d.Name, Detail: err.Error()}
		}
		if !ok {
			return models.CheckResult{Check: c.raw, Status: "failed", Device: d.Name, Detail: detail}
		}
	}
	return models.CheckResult{Check: c.raw, Status: "passed", Detail: devicesPassed(judged)}
}

// checkMetric compares a device's hourly rate of error logs or failed spans
// since it installed with a number, or with its rate over the same length of
// time before the update.
func checkMetric(ctx context.Context, c check, d models.Device, since, now, before time.Time) (bool, string, error) {
	window := now.Sub(since)
	if window < time.Minute {
		window = time.Minute
	}
	count := func(from, to time.Time) (int, error) {
		if c.metric == "error_logs" {
			return model.Query[models.DeviceLog]().WhereEq("device_id", d.ID).WhereEq("level", "error").
				WhereGe("logged_at", from).WhereLt("logged_at", to).Count(ctx)
		}
		return model.Query[models.DeviceSpan]().WhereEq("device_id", d.ID).WhereEq("status", "error").
			WhereGe("started_at", from).WhereLt("started_at", to).Count(ctx)
	}

	after, err := count(since, now)
	if err != nil {
		return false, "", err
	}
	rate := float64(after) / window.Hours()
	target := c.value
	targetText := strconv.FormatFloat(c.value, 'f', -1, 64)
	if c.baseline {
		prior, err := count(before.Add(-window), before)
		if err != nil {
			return false, "", err
		}
		target = float64(prior) / window.Hours()
		targetText = fmt.Sprintf("%.1f/h before the update", target)
	}
	ok := compare(rate, c.op, target)
	return ok, fmt.Sprintf("%.1f/h (%d in %s), expected %s %s", rate, after, window.Round(time.Minute), c.op, targetText), nil
}

func checkReading(ctx context.Context, c check, d models.Device, since, now time.Time) (bool, string, error) {
	channel, field, _ := strings.Cut(c.metric, ".")
	readings, err := model.Query[models.DeviceReading]().WhereEq("device_id", d.ID).WhereEq("channel", channel).
		WhereGe("read_at", since).WhereLe("read_at", now).Get(ctx)
	if err != nil {
		return false, "", err
	}
	seen := 0
	for _, r := range readings {
		v, ok := r.Fields.V[field]
		if !ok {
			continue
		}
		seen++
		if !compare(v, c.op, c.value) {
			return false, fmt.Sprintf("%s was %s at %s", c.metric, strconv.FormatFloat(v, 'f', -1, 64), r.ReadAt.UTC().Format(time.RFC3339)), nil
		}
	}
	if seen == 0 {
		return false, "no " + c.metric + " readings since the update", nil
	}
	return true, "", nil
}

func checkCall(ctx context.Context, c check, d models.Device) (bool, string, error) {
	res, err := services.From(ctx).Bus.CallFunction(ctx, d.ID, c.metric, "", 15*time.Second)
	if err != nil {
		return false, "", fmt.Errorf("call %s: %w", c.metric, err)
	}
	if res.Error != "" {
		return false, "call " + c.metric + ": " + res.Error, nil
	}
	v, ok := toFloat(res.ReturnValue)
	if !ok {
		return false, fmt.Sprintf("%s returned %v, not a number", c.metric, res.ReturnValue), nil
	}
	return compare(v, c.op, c.value), fmt.Sprintf("%s returned %s", c.metric, strconv.FormatFloat(v, 'f', -1, 64)), nil
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil && !math.IsNaN(f)
	}
	return 0, false
}

func failWave(ctx context.Context, rollout *models.Rollout, wave *models.RolloutWave, results []models.CheckResult) error {
	now := date.Now(ctx)
	wave.Status = models.WaveStatusFailed
	wave.FinishedAt = &now
	if err := saveResults(ctx, wave, results, nil); err != nil {
		return err
	}

	failed := results[len(results)-1]
	reason := fmt.Sprintf("wave %d (%s): %s failed", wave.Position+1, wave.Name, failed.Check)
	if failed.Device != "" {
		reason += " on " + failed.Device
	}
	if failed.Detail != "" {
		reason += ": " + failed.Detail
	}
	if err := model.Update(ctx, rollout, db.Values{"status": models.RolloutStatusHalted, "halted_reason": reason}); err != nil {
		return err
	}
	publishRolloutEvent(ctx, *rollout, "rollout/halted", wave, reason)
	return nil
}

func finishRollout(ctx context.Context, rollout *models.Rollout, status, reason string) error {
	now := date.Now(ctx)
	if err := model.Update(ctx, rollout, db.Values{"status": status, "finished_at": &now}); err != nil {
		return err
	}
	publishRolloutEvent(ctx, *rollout, "rollout/"+status, nil, reason)

	switch status {
	case models.RolloutStatusCompleted:
		return PromoteRolloutRelease(ctx, *rollout)
	case models.RolloutStatusAborted:
		return ResumeFleetFirmware(ctx, *rollout)
	}
	return nil
}

// ContinueRollout passes the current wave on a person's or agent's say-so: a
// wave waiting on its manual check, or a halted wave they accept anyway.
func ContinueRollout(ctx context.Context, id int64, by, note string) (models.Rollout, error) {
	rolloutMu.Lock()
	defer rolloutMu.Unlock()

	rollout, err := model.Find[models.Rollout](ctx, id)
	if err != nil {
		return models.Rollout{}, err
	}
	if rollout.Status != models.RolloutStatusWaiting && rollout.Status != models.RolloutStatusHalted {
		return models.Rollout{}, ErrRolloutNotWaiting
	}

	wave, err := model.Query[models.RolloutWave]().WhereEq("rollout_id", id).WhereEq("position", rollout.CurrentWave).First(ctx)
	if err != nil {
		return models.Rollout{}, err
	}

	now := date.Now(ctx)
	results := wave.Results.V
	detail := "continued by " + by
	if rollout.Status == models.RolloutStatusHalted {
		detail = "failure overridden by " + by
	}
	manual := models.CheckResult{Check: "manual", Status: "passed", Detail: detail}
	if n := len(results); n > 0 && results[n-1].Check == "manual" {
		results[n-1] = manual
	} else {
		results = append(results, manual)
	}
	wave.Results = db.NewJSON(results)
	wave.Status = models.WaveStatusPassed
	wave.FinishedAt = &now
	wave.ContinuedBy = by
	wave.Note = note
	if err := model.Save(ctx, &wave); err != nil {
		return models.Rollout{}, err
	}

	if err := model.Update(ctx, &rollout, db.Values{
		"status":        models.RolloutStatusRunning,
		"halted_reason": "",
		"current_wave":  rollout.CurrentWave + 1,
	}); err != nil {
		return models.Rollout{}, err
	}
	publishRolloutEvent(ctx, rollout, "rollout/continued", &wave, note)

	if err := evaluate(ctx, id); err != nil {
		return models.Rollout{}, err
	}
	return LoadRollout(ctx, id)
}

// AbortRollout stops a rollout for good and withdraws its offers to devices
// that have not started the update.
func AbortRollout(ctx context.Context, id int64, by, note string) (models.Rollout, error) {
	rolloutMu.Lock()
	defer rolloutMu.Unlock()

	rollout, err := model.Find[models.Rollout](ctx, id)
	if err != nil {
		return models.Rollout{}, err
	}
	if rollout.Status == models.RolloutStatusCompleted || rollout.Status == models.RolloutStatusAborted {
		return models.Rollout{}, ErrRolloutFinished
	}

	waveIDs, err := model.Query[models.RolloutWave]().WhereEq("rollout_id", id).Pluck[int64](ctx, "id")
	if err != nil {
		return models.Rollout{}, err
	}
	if len(waveIDs) > 0 {
		now := date.Now(ctx)
		if _, err := model.Query[models.OTADeployment]().
			WhereIn("rollout_wave_id", waveIDs).
			WhereIn("status", []string{models.OTAStatusPending, models.OTAStatusDeferred}).
			Update(ctx, db.Values{"status": models.OTAStatusFailed, "error_message": "rollout aborted", "completed_at": &now}); err != nil {
			return models.Rollout{}, err
		}
	}

	reason := "aborted by " + by
	if note != "" {
		reason += ": " + note
	}
	if err := model.Update(ctx, &rollout, db.Values{"halted_reason": reason}); err != nil {
		return models.Rollout{}, err
	}
	if err := finishRollout(ctx, &rollout, models.RolloutStatusAborted, reason); err != nil {
		return models.Rollout{}, err
	}
	return LoadRollout(ctx, id)
}

func publishRolloutEvent(ctx context.Context, rollout models.Rollout, name string, wave *models.RolloutWave, reason string) {
	payload := map[string]any{
		"rollout_id":  rollout.ID,
		"rollout_uid": rollout.UID,
		"release_id":  rollout.ReleaseID,
		"status":      rollout.Status,
	}
	if wave != nil {
		payload["wave"] = wave.Position + 1
		payload["wave_name"] = wave.Name
		payload["wave_status"] = wave.Status
	}
	if reason != "" {
		payload["reason"] = reason
	}
	data, _ := json.Marshal(payload)
	_, _ = PublishEvent(ctx, PublishEventInput{
		TeamID:     rollout.TeamID,
		Name:       name,
		Data:       string(data),
		SourceName: "rollout",
		Fleet:      rollout.Fleet,
	})

	payload["change"] = strings.TrimPrefix(name, "rollout/")
	payload["fleet"] = rollout.Fleet
	Notify(ctx, Notice{
		TeamID: rollout.TeamID, Type: models.WebhookRolloutStateChanged, Fleet: rollout.Fleet,
		Subject: map[string]any{"kind": "rollout", "id": strconv.FormatInt(rollout.ID, 10), "name": rollout.UID},
		Data:    payload,
	})
}

func devicesPassed(n int) string {
	if n == 1 {
		return "1 device"
	}
	return fmt.Sprintf("%d devices", n)
}
