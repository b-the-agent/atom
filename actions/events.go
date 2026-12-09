package actions

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/models"
	"app/services"
)

// Limits match Particle's and go to every device in its connected frame.
const (
	MaxEventName       = 64
	MaxEventData       = 16384
	MaxVariableName    = 64
	MaxVariableValue   = 1024
	MaxFunctionName    = 64
	MaxFunctionArg     = 1024
	MaxLedgerData      = 16384
	PublishBurst       = 4
	PublishPerSecond   = 1
	SystemEventPrefix  = "atom/"
	DefaultContentType = "text/plain"
)

func Limits() map[string]int {
	return map[string]int{
		"max_event_name":     MaxEventName,
		"max_event_data":     MaxEventData,
		"max_variable_name":  MaxVariableName,
		"max_variable_value": MaxVariableValue,
		"max_function_name":  MaxFunctionName,
		"max_function_arg":   MaxFunctionArg,
		"max_ledger_data":    MaxLedgerData,
		"publish_burst":      PublishBurst,
		"publish_per_second": PublishPerSecond,
	}
}

var binaryContentTypes = map[string]bool{
	"application/octet-stream": true,
	"image/jpeg":               true,
	"image/png":                true,
}

// ValidateClientEvent checks an event a device or API client publishes.
func ValidateClientEvent(name, data, contentType string) error {
	switch {
	case name == "":
		return errors.New("event name is required")
	case len(name) > MaxEventName:
		return fmt.Errorf("event name is longer than %d bytes", MaxEventName)
	case strings.HasPrefix(name, SystemEventPrefix):
		return fmt.Errorf("event names starting with %q are reserved", SystemEventPrefix)
	case len(data) > MaxEventData:
		return fmt.Errorf("event data is longer than %d bytes", MaxEventData)
	}

	switch {
	case contentType == "" || contentType == DefaultContentType:
	case contentType == "application/json":
		if data != "" && !json.Valid([]byte(data)) {
			return errors.New("event data is not valid JSON")
		}
	case binaryContentTypes[contentType]:
		if _, err := base64.StdEncoding.DecodeString(data); err != nil {
			return errors.New("binary event data must be base64")
		}
	default:
		return fmt.Errorf("unsupported content type %q", contentType)
	}

	return nil
}

type PublishEventInput struct {
	TeamID         int64
	Name           string
	Data           string
	ContentType    string
	SourceDeviceID *int64
	SourceName     string
	Fleet          string
	TTLSeconds     int
	Private        bool
}

func PublishEvent(ctx context.Context, in PublishEventInput) (models.DeviceEvent, error) {
	fleet := in.Fleet
	if fleet == "" {
		fleet = "default"
	}

	ttl := in.TTLSeconds
	if ttl <= 0 {
		ttl = 60
	}

	sourceName := in.SourceName
	if sourceName == "" {
		sourceName = "api"
	}

	contentType := in.ContentType
	if contentType == "" {
		contentType = DefaultContentType
	}

	ev := models.DeviceEvent{
		TeamID:         in.TeamID,
		Name:           in.Name,
		Data:           in.Data,
		ContentType:    contentType,
		SourceDeviceID: in.SourceDeviceID,
		SourceName:     sourceName,
		Fleet:          fleet,
		TTLSeconds:     ttl,
		Private:        in.Private,
		PublishedAt:    date.Now(ctx),
	}
	if err := model.Create(ctx, &ev); err != nil {
		return models.DeviceEvent{}, fmt.Errorf("persist device event: %w", err)
	}

	services.From(ctx).Bus.Publish(ev)

	subject := map[string]any{"kind": "event", "id": strconv.FormatInt(ev.ID, 10), "name": ev.Name}
	if ev.SourceDeviceID != nil {
		subject = map[string]any{"kind": "device", "id": strconv.FormatInt(*ev.SourceDeviceID, 10), "name": ev.SourceName}
	}
	Notify(ctx, Notice{
		TeamID: ev.TeamID, Type: models.WebhookDeviceEvent, Fleet: ev.Fleet, DeviceID: ev.SourceDeviceID, EventName: ev.Name,
		Subject: subject,
		Data: map[string]any{
			"name": ev.Name, "data": ev.Data, "content_type": ev.ContentType, "fleet": ev.Fleet,
			"event_id": ev.ID, "published_at": ev.PublishedAt,
		},
	})

	return ev, nil
}

// PublishSystemEvent publishes one of the cloud's own atom/* events about a
// device, like Particle's spark/* events.
func PublishSystemEvent(ctx context.Context, device models.Device, name, data string) {
	contentType := DefaultContentType
	if json.Valid([]byte(data)) && strings.HasPrefix(data, "{") {
		contentType = "application/json"
	}

	_, _ = PublishEvent(ctx, PublishEventInput{
		TeamID:         device.TeamID,
		Name:           SystemEventPrefix + name,
		Data:           data,
		ContentType:    contentType,
		SourceDeviceID: &device.ID,
		SourceName:     device.Name,
		Fleet:          device.Fleet,
		Private:        true,
	})
}

// Device changes a fleet's subscribers hear about, so an app such as Home
// Assistant adds a device the moment it joins the fleet and drops it when
// it leaves.
const (
	DeviceAdded   = "added"
	DeviceRemoved = "removed"
	DeviceUpdated = "updated"
)

// PublishDeviceChange publishes atom/device/<change> to the device's fleet,
// or to fleet when it is set (the fleet a moved device left). Its data is
// the device's id, uid, name, fleet, and approval.
func PublishDeviceChange(ctx context.Context, device models.Device, change, fleet string) {
	if fleet == "" {
		fleet = device.Fleet
	}
	data := mustJSON(map[string]any{
		"id":       device.ID,
		"uid":      device.UID,
		"name":     device.Name,
		"fleet":    device.Fleet,
		"approval": cmpOrString(device.Approval, models.ApprovalApproved),
	})

	in := PublishEventInput{
		TeamID:      device.TeamID,
		Name:        SystemEventPrefix + "device/" + change,
		Data:        data,
		ContentType: "application/json",
		SourceName:  device.Name,
		Fleet:       fleet,
		Private:     true,
	}
	// A deleted device can't be an event's source.
	if change != DeviceRemoved {
		in.SourceDeviceID = &device.ID
	}
	_, _ = PublishEvent(ctx, in)

	// A live connection keeps the fleet the device had when it connected, so a
	// moved device reconnects to report, and hear events, in its new one.
	if change == DeviceRemoved && fleet != device.Fleet {
		services.From(ctx).Bus.DisconnectDevice(device.ID)
	}
}
