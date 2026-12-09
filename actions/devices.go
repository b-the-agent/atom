package actions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/eventbus"
	"app/models"
	"app/services"
)

func GenerateDeviceUID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate device uid: %w", err)
	}

	return "dev_" + hex.EncodeToString(b[:]), nil
}

// NormalizeTags trims tags and drops empty and repeated ones, keeping their order.
func NormalizeTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag != "" && len(tag) <= 64 && !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}

func LoadVariablesMap(ctx context.Context, deviceID int64) (map[string]any, error) {
	rows, err := model.Query[models.DeviceVariable]().
		WhereEq("device_id", deviceID).
		OrderBy("key").
		Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("load device variables: %w", err)
	}

	vars := make(map[string]any, len(rows))
	for _, row := range rows {
		vars[row.Key] = row.DecodeValue()
	}

	return vars, nil
}

func LoadVariablesForDevices(ctx context.Context, deviceIDs []int64) (map[int64]map[string]any, error) {
	result := make(map[int64]map[string]any, len(deviceIDs))
	if len(deviceIDs) == 0 {
		return result, nil
	}

	rows, err := model.Query[models.DeviceVariable]().
		WhereIn("device_id", deviceIDs).
		OrderBy("key").
		Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("load device variables batch: %w", err)
	}

	for _, row := range rows {
		if result[row.DeviceID] == nil {
			result[row.DeviceID] = make(map[string]any)
		}
		result[row.DeviceID][row.Key] = row.DecodeValue()
	}

	return result, nil
}

func HydrateDevice(ctx context.Context, d *models.Device) error {
	vars, err := LoadVariablesMap(ctx, d.ID)
	if err != nil {
		return err
	}
	d.Hydrate(vars)

	return nil
}

func HydrateDevices(ctx context.Context, devices []models.Device) error {
	ids := make([]int64, len(devices))
	for i := range devices {
		ids[i] = devices[i].ID
	}

	byDevice, err := LoadVariablesForDevices(ctx, ids)
	if err != nil {
		return err
	}

	for i := range devices {
		devices[i].Hydrate(byDevice[devices[i].ID])
	}

	return nil
}

// RecordDeviceInfo merges fields into what the device has reported about
// itself, keeping keys it did not resend, and tells open consoles.
func RecordDeviceInfo(ctx context.Context, bus *eventbus.Hub, device *models.Device, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}

	info := device.DecodeInfo()
	for k, v := range fields {
		if k != "" {
			info[k] = v
		}
	}
	encoded, err := json.Marshal(info)
	if err != nil {
		return fmt.Errorf("marshal device info: %w", err)
	}

	now := date.Now(ctx)
	if err := model.Update(ctx, device, db.Values{"info_json": string(encoded), "info_updated_at": &now}); err != nil {
		return fmt.Errorf("update device info: %w", err)
	}
	device.InfoJSON = string(encoded)
	device.InfoUpdatedAt = &now

	bus.BroadcastInfo(eventbus.InfoEvent{
		Fleet:     device.Fleet,
		TeamID:    device.TeamID,
		DeviceID:  device.ID,
		Info:      info,
		UpdatedAt: now,
	})

	return nil
}

var (
	ErrVariableName  = fmt.Errorf("variable names must be 1 to %d bytes", MaxVariableName)
	ErrVariableValue = fmt.Errorf("variable values must be at most %d bytes of JSON", MaxVariableValue)
)

func UpsertVariable(ctx context.Context, deviceID int64, key string, value any) (any, error) {
	if key == "" || len(key) > MaxVariableName {
		return nil, ErrVariableName
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("marshal variable value: %w", err)
	}
	if len(encoded) > MaxVariableValue {
		return nil, ErrVariableValue
	}

	existing, err := model.Query[models.DeviceVariable]().
		WhereEq("device_id", deviceID).
		WhereEq("key", key).
		First(ctx)
	if err == nil {
		changed := existing.ValueJSON != string(encoded)
		if err := model.Update(ctx, &existing, db.Values{"value_json": string(encoded)}); err != nil {
			return nil, fmt.Errorf("update device variable: %w", err)
		}
		if changed {
			recordVariableSample(ctx, deviceID, key, (&models.DeviceVariable{ValueJSON: string(encoded)}).DecodeValue())
		}

		return existing.DecodeValue(), nil
	}

	var notFound *db.NotFoundError
	if !errors.As(err, &notFound) {
		return nil, fmt.Errorf("lookup device variable: %w", err)
	}

	v := models.DeviceVariable{
		DeviceID:  deviceID,
		Key:       key,
		ValueJSON: string(encoded),
	}
	if err := model.Create(ctx, &v); err != nil {
		return nil, fmt.Errorf("create device variable: %w", err)
	}
	recordVariableSample(ctx, deviceID, key, v.DecodeValue())

	return v.DecodeValue(), nil
}

// DeviceHello is what a device reports about itself after connecting, like
// Particle's HELLO and DESCRIBE messages.
type DeviceHello struct {
	FirmwareVersion string
	Functions       []string
	Variables       map[string]any
	VariableTypes   map[string]string
	ResetReason     string
	ResetReasonData string
	SafeMode        bool
	Components      []models.DeviceComponent
}

// maxComponents bounds what one device can store; real firmware announces a handful.
const maxComponents = 64

// HelloComponents keeps the components a hello can store: named and typed,
// at most maxComponents of them.
func HelloComponents(components []models.DeviceComponent) []models.DeviceComponent {
	kept := make([]models.DeviceComponent, 0, len(components))
	for _, c := range components {
		if c.Name == "" || c.Type == "" {
			continue
		}
		if len(kept) == maxComponents {
			break
		}
		kept = append(kept, c)
	}

	return kept
}

func ApplyDeviceHello(ctx context.Context, device *models.Device, hello DeviceHello) error {
	now := date.Now(ctx)
	updates := db.Values{
		"online":         true,
		"last_seen_at":   &now,
		"safe_mode":      hello.SafeMode,
		"sleeping_until": (*time.Time)(nil),
	}
	if hello.FirmwareVersion != "" {
		updates["firmware_version"] = hello.FirmwareVersion
	}
	if hello.Functions != nil {
		names := make([]string, 0, len(hello.Functions))
		for _, name := range hello.Functions {
			if name != "" && len(name) <= MaxFunctionName {
				names = append(names, name)
			}
		}
		updates["functions_json"] = mustJSON(names)
	}
	if hello.VariableTypes != nil {
		updates["variable_types_json"] = mustJSON(hello.VariableTypes)
	}
	if hello.ResetReason != "" {
		updates["last_reset_reason"] = hello.ResetReason
	}
	// A hello describes the whole device, so firmware without components clears the list.
	updates["components_json"] = mustJSON(HelloComponents(hello.Components))
	componentsChanged := updates["components_json"] != device.ComponentsJSON

	if err := model.Update(ctx, device, updates); err != nil {
		return fmt.Errorf("update device from hello: %w", err)
	}

	for k, v := range hello.Variables {
		_, _ = UpsertVariable(ctx, device.ID, k, v)
	}

	if hello.ResetReason != "" {
		settleRestartCommands(ctx, *device, hello.ResetReason)

		data := hello.ResetReason
		if hello.ResetReasonData != "" {
			data += ", " + hello.ResetReasonData
		}
		PublishSystemEvent(ctx, *device, "device/last_reset", data)
	}
	if hello.SafeMode {
		PublishSystemEvent(ctx, *device, "status/safe-mode", mustJSON(device.DecodeInfo()))
	}
	// New firmware can bring new components, which an app shows as new entities.
	if componentsChanged {
		PublishDeviceChange(ctx, *device, DeviceUpdated, "")
	}

	return nil
}

// RecordDeviceGoodbye remembers why a device is about to disconnect, so the
// console can tell a planned sleep from a dropped connection.
func RecordDeviceGoodbye(ctx context.Context, device *models.Device, reason string, sleepSeconds int) error {
	updates := db.Values{"last_disconnect_reason": reason}
	if sleepSeconds > 0 {
		until := date.Now(ctx).Add(time.Duration(sleepSeconds) * time.Second)
		updates["sleeping_until"] = &until
	}

	return model.Update(ctx, device, updates)
}

// keptVitals is how many vitals rows each device keeps.
const keptVitals = 500

// RecordVitals stores a device's diagnostics in Particle's expanded layout and
// publishes them as atom/device/diagnostics/update.
func RecordVitals(ctx context.Context, device models.Device, vitals, service map[string]any) (models.DeviceVital, error) {
	payload := mustJSON(map[string]any{"device": vitals, "service": service})

	row := models.DeviceVital{
		TeamID:      device.TeamID,
		DeviceID:    device.ID,
		PayloadJSON: payload,
	}
	if err := model.Create(ctx, &row); err != nil {
		return models.DeviceVital{}, fmt.Errorf("store vitals: %w", err)
	}
	row.Payload = json.RawMessage(payload)

	oldest, err := model.Query[models.DeviceVital]().
		WhereEq("device_id", device.ID).
		OrderByDesc("id").
		Offset(keptVitals).
		First(ctx)
	if err == nil {
		_, _ = model.Query[models.DeviceVital]().
			WhereEq("device_id", device.ID).
			Where("id", "<=", oldest.ID).
			Delete(ctx)
	}

	PublishSystemEvent(ctx, device, "device/diagnostics/update", payload)

	return row, nil
}

func mustJSON(v any) string {
	encoded, err := json.Marshal(v)
	if err != nil {
		return "null"
	}

	return string(encoded)
}

// DeviceCommands are the device.command values a device understands.
var DeviceCommands = []string{"reset", "safe_mode", "factory_reset", "setup", "vitals"}

// SendDeviceCommand records a command and sends it to the device. It returns
// sent == false, and keeps no record, when the device is offline.
func SendDeviceCommand(ctx context.Context, device models.Device, command string) (models.DeviceCommand, bool, error) {
	cmd := models.DeviceCommand{
		TeamID:   device.TeamID,
		DeviceID: device.ID,
		UID:      "cmd_" + randomHex(),
		Command:  command,
		Status:   models.CommandStatusSent,
	}
	if err := model.Create(ctx, &cmd); err != nil {
		return models.DeviceCommand{}, false, fmt.Errorf("record device command: %w", err)
	}

	sent := services.From(ctx).Bus.SendToDevice(device.ID, map[string]any{
		"type":       "device.command",
		"command":    command,
		"command_id": cmd.UID,
	})
	if !sent {
		_ = model.Delete(ctx, &cmd)
	}

	return cmd, sent, nil
}

// RecordCommandResult applies a device.command.result. A finished command
// keeps its outcome, so a late or repeated reply cannot reopen it.
func RecordCommandResult(ctx context.Context, device models.Device, commandID, status, errMsg string) error {
	if !models.IsValidCommandResult(status) {
		return fmt.Errorf("invalid command status %q", status)
	}

	cmd, err := model.Query[models.DeviceCommand]().
		WhereEq("device_id", device.ID).
		WhereEq("uid", commandID).
		First(ctx)
	if err != nil {
		return fmt.Errorf("find device command: %w", err)
	}
	if cmd.Status != models.CommandStatusSent && cmd.Status != models.CommandStatusDeferred {
		return nil
	}

	return finishCommand(ctx, device, cmd, status, errMsg)
}

func finishCommand(ctx context.Context, device models.Device, cmd models.DeviceCommand, status, errMsg string) error {
	updates := db.Values{"status": status, "error_message": errMsg}
	if status != models.CommandStatusDeferred {
		now := date.Now(ctx)
		updates["completed_at"] = &now
	}
	if err := model.Update(ctx, &cmd, updates); err != nil {
		return fmt.Errorf("update device command: %w", err)
	}

	PublishSystemEvent(ctx, device, "device/command", mustJSON(cmd))

	return nil
}

// restartReasons is the reset reason a device reports after running each
// restarting command.
var restartReasons = map[string]string{
	"reset":         "user",
	"safe_mode":     "safe_mode",
	"factory_reset": "factory_reset",
}

// settleRestartCommands closes the restarting commands still open when a
// device boots: one whose restart the reset reason shows is done, even if its
// result never left the device, and the others died with the old boot.
func settleRestartCommands(ctx context.Context, device models.Device, resetReason string) {
	open, err := model.Query[models.DeviceCommand]().
		WhereEq("device_id", device.ID).
		WhereIn("status", []string{models.CommandStatusSent, models.CommandStatusDeferred}).
		WhereIn("command", []string{"reset", "safe_mode", "factory_reset"}).
		OrderByDesc("id").
		Get(ctx)
	if err != nil {
		return
	}

	matched := false
	for _, cmd := range open {
		if !matched && restartReasons[cmd.Command] == resetReason {
			matched = true
			_ = finishCommand(ctx, device, cmd, models.CommandStatusDone, "")
			continue
		}
		_ = finishCommand(ctx, device, cmd, models.CommandStatusFailed, "the device restarted before running it")
	}
}

func randomHex() string {
	var b [8]byte
	_, _ = rand.Read(b[:])

	return hex.EncodeToString(b[:])
}
