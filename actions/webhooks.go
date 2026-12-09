package actions

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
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

// webhookRetries is how long Atom waits before each retry of a delivery the
// endpoint did not accept; after the last it gives up.
var webhookRetries = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 12 * time.Hour}

// offlineGrace holds back device.offline so a device that reconnects at once,
// as it does after moving fleets or a network blip, sends nothing.
const offlineGrace = 30 * time.Second

const (
	webhookTimeout   = 10 * time.Second
	webhookBatch     = 20
	webhookWorkers   = 4
	webhookRetention = 7 * 24 * time.Hour
)

// Notice is something that happened in a team that webhooks may report.
type Notice struct {
	TeamID int64
	Type   string
	// Fleet and DeviceID decide which endpoints' filters it passes.
	Fleet    string
	DeviceID *int64
	// EventName is the device event's name, for device.event.
	EventName string
	Subject   map[string]any
	Data      map[string]any
}

// DeviceSubject is the subject of a notice about a device.
func DeviceSubject(device models.Device) map[string]any {
	return map[string]any{"kind": "device", "id": strconv.FormatInt(device.ID, 10), "name": device.Name}
}

func deviceData(device models.Device, extra map[string]any) map[string]any {
	data := map[string]any{"uid": device.UID, "fleet": device.Fleet}
	for k, v := range extra {
		data[k] = v
	}
	return data
}

// NotifyPresence reports a device coming online or going offline. reason is
// what the device said in device.goodbye, or "" when it vanished.
func NotifyPresence(ctx context.Context, device models.Device, online bool, reason string) {
	if online {
		// Coming back within the grace cancels the offline notice, and this one.
		blips, err := model.Query[models.WebhookDelivery]().
			WhereEq("device_id", device.ID).
			WhereEq("type", models.WebhookDeviceOffline).
			WhereEq("attempts", 0).
			Where("next_attempt_at", ">", date.Now(ctx)).
			Delete(ctx)
		if err == nil && blips > 0 {
			return
		}
		Notify(ctx, Notice{TeamID: device.TeamID, Type: models.WebhookDeviceOnline, Fleet: device.Fleet, DeviceID: &device.ID,
			Subject: DeviceSubject(device), Data: deviceData(device, nil)})
		return
	}

	if reason == "" {
		reason = "lost"
	}
	Notify(ctx, Notice{TeamID: device.TeamID, Type: models.WebhookDeviceOffline, Fleet: device.Fleet, DeviceID: &device.ID,
		Subject: DeviceSubject(device), Data: deviceData(device, map[string]any{"reason": reason})})
}

// Notify queues a notice for every enabled endpoint of its team whose filters
// it passes. Delivery happens on the deliver-webhooks tick.
func Notify(ctx context.Context, n Notice) {
	hooks, err := model.Query[models.Webhook]().WhereEq("team_id", n.TeamID).WhereEq("enabled", true).Get(ctx)
	if err != nil || len(hooks) == 0 {
		return
	}
	hooks = slices.DeleteFunc(hooks, func(w models.Webhook) bool {
		w.Hydrate()
		return !wants(w, n)
	})
	if len(hooks) == 0 {
		return
	}

	team, err := model.Find[models.Team](ctx, n.TeamID)
	if err != nil {
		return
	}
	id, payload := noticePayload(ctx, team, n)
	due := date.Now(ctx)
	if n.Type == models.WebhookDeviceOffline {
		due = due.Add(offlineGrace)
	}
	for _, w := range hooks {
		delivery := models.WebhookDelivery{
			TeamID: n.TeamID, WebhookID: w.ID, EventID: id, Type: n.Type, Payload: payload, NextAttemptAt: &due,
		}
		delivery.DeviceID = n.DeviceID
		if err := model.Create(ctx, &delivery); err != nil {
			slog.ErrorContext(ctx, "queue webhook delivery", "webhook", w.ID, "error", err)
		}
	}
}

func wants(w models.Webhook, n Notice) bool {
	if len(w.Types) > 0 && !slices.Contains(w.Types, n.Type) {
		return false
	}
	// Every device event would be a flood, so device.event needs a prefix.
	if n.Type == models.WebhookDeviceEvent &&
		!slices.ContainsFunc(w.Prefixes, func(p string) bool { return strings.HasPrefix(n.EventName, p) }) {
		return false
	}
	if len(w.DeviceIDs) > 0 && (n.DeviceID == nil || !slices.Contains(w.DeviceIDs, *n.DeviceID)) {
		return false
	}
	if len(w.Fleets) > 0 && !slices.Contains(w.Fleets, n.Fleet) {
		return false
	}
	return true
}

func noticePayload(ctx context.Context, team models.Team, n Notice) (string, string) {
	var b [12]byte
	_, _ = rand.Read(b[:])
	id := "evt_" + hex.EncodeToString(b[:])
	data := n.Data
	if data == nil {
		data = map[string]any{}
	}

	return id, mustJSON(map[string]any{
		"id":         id,
		"type":       n.Type,
		"source":     "atom",
		"occurredAt": date.Now(ctx).UTC().Format(time.RFC3339Nano),
		"team":       map[string]any{"id": strconv.FormatInt(team.ID, 10), "slug": team.Slug},
		"subject":    n.Subject,
		"data":       data,
	})
}

// SignWebhook is the Atom-Signature header for body sent at t.
func SignWebhook(secret string, t time.Time, body []byte) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + string(body)))
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

var lastWebhookPrune time.Time

// DeliverWebhooks sends the deliveries that are due, a few at a time, and
// prunes old ones once an hour. It runs on the deliver-webhooks tick.
func DeliverWebhooks(ctx context.Context) error {
	now := date.Now(ctx)
	if now.Sub(lastWebhookPrune) > time.Hour {
		if _, err := model.Query[models.WebhookDelivery]().Where("created_at", "<", now.Add(-webhookRetention)).Delete(ctx); err != nil {
			return err
		}
		lastWebhookPrune = now
	}

	due, err := model.Query[models.WebhookDelivery]().
		WhereNull("delivered_at").
		WhereNull("failed_at").
		Where("next_attempt_at", "<=", now).
		OrderBy("next_attempt_at").
		Limit(webhookBatch).
		Get(ctx)
	if err != nil {
		return err
	}

	work := make(chan models.WebhookDelivery)
	var wg sync.WaitGroup
	for range min(webhookWorkers, len(due)) {
		wg.Go(func() {
			for d := range work {
				if _, err := SendWebhookDelivery(ctx, d); err != nil {
					slog.ErrorContext(ctx, "send webhook", "delivery", d.ID, "error", err)
				}
			}
		})
	}
	for _, d := range due {
		work <- d
	}
	close(work)
	wg.Wait()

	return nil
}

// SendWebhookDelivery posts a delivery once and records how it went, scheduling
// the next retry when the endpoint did not accept it.
func SendWebhookDelivery(ctx context.Context, d models.WebhookDelivery) (models.WebhookDelivery, error) {
	hook, err := model.Find[models.Webhook](ctx, d.WebhookID)
	if err != nil {
		return d, err
	}

	now := date.Now(ctx)
	if !hook.Enabled && d.Type != models.WebhookTest {
		err := model.Update(context.WithoutCancel(ctx), &d, db.Values{"failed_at": &now, "next_attempt_at": nil, "last_error": "endpoint paused"})
		return d, err
	}

	status, sendErr := postWebhook(ctx, hook, d)
	updates := db.Values{"attempts": d.Attempts + 1, "last_status": status, "last_error": ""}
	switch {
	case sendErr == nil:
		updates["delivered_at"] = &now
		updates["next_attempt_at"] = nil
	default:
		updates["last_error"] = sendErr.Error()
		if d.Attempts < len(webhookRetries) {
			updates["next_attempt_at"] = now.Add(webhookRetries[d.Attempts])
		} else {
			updates["failed_at"] = &now
			updates["next_attempt_at"] = nil
		}
	}
	if err := model.Update(context.WithoutCancel(ctx), &d, updates); err != nil {
		return d, err
	}

	return d, nil
}

func postWebhook(ctx context.Context, hook models.Webhook, d models.WebhookDelivery) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, webhookTimeout)
	defer cancel()

	body := []byte(d.Payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Atom-Webhooks/1")
	req.Header.Set("Atom-Event-Id", d.EventID)
	req.Header.Set("Atom-Signature", SignWebhook(hook.Secret.Value, date.Now(ctx), body))

	res, err := services.From(ctx).Egress.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))

	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, fmt.Errorf("endpoint answered %d", res.StatusCode)
	}
	return res.StatusCode, nil
}

// TestWebhook sends a webhook.test notice to one endpoint now and returns how
// it went. Failures retry like any delivery.
func TestWebhook(ctx context.Context, hook models.Webhook) (models.WebhookDelivery, error) {
	team, err := model.Find[models.Team](ctx, hook.TeamID)
	if err != nil {
		return models.WebhookDelivery{}, err
	}
	id, payload := noticePayload(ctx, team, Notice{
		Type: models.WebhookTest, Subject: map[string]any{"kind": "webhook", "id": strconv.FormatInt(hook.ID, 10), "name": hook.Name},
	})
	// Not due yet, so the tick leaves it to this send.
	later := date.Now(ctx).Add(time.Minute)
	delivery := models.WebhookDelivery{
		TeamID: hook.TeamID, WebhookID: hook.ID, EventID: id, Type: models.WebhookTest, Payload: payload, NextAttemptAt: &later,
	}
	if err := model.Create(ctx, &delivery); err != nil {
		return delivery, err
	}

	return SendWebhookDelivery(ctx, delivery)
}
