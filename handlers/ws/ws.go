package ws

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/tracing"
	"go.opentelemetry.io/otel/trace"

	"app/actions"
	"app/eventbus"
	"app/middleware"
	"app/models"
	"app/services"
	"app/telemetry"
)

type clientFrame struct {
	Type            string          `json:"type"`
	Prefix          string          `json:"prefix,omitempty"`
	Fleet           string          `json:"fleet,omitempty"`
	Name            string          `json:"name,omitempty"`
	Data            json.RawMessage `json:"data,omitempty"`
	Private         bool            `json:"private,omitempty"`
	Variables       map[string]any  `json:"variables,omitempty"`
	Functions       []string        `json:"functions,omitempty"`
	FirmwareVersion string          `json:"firmware_version,omitempty"`
	Info            map[string]any  `json:"info,omitempty"`
	Key             string          `json:"key,omitempty"`
	Value           any             `json:"value,omitempty"`
	CallID          string          `json:"call_id,omitempty"`
	ReturnValue     any             `json:"return_value,omitempty"`
	Error           string          `json:"error,omitempty"`
	DeploymentID    int64           `json:"deployment_id,omitempty"`
	Status          string          `json:"status,omitempty"`
	Progress        int             `json:"progress,omitempty"`

	// telemetry frames
	Now     int64                    `json:"now,omitempty"`
	Spans   []telemetry.DeviceSpan   `json:"spans,omitempty"`
	Logs    []telemetry.DeviceLog    `json:"logs,omitempty"`
	Records []telemetry.DeviceRecord `json:"records,omitempty"`
	Dropped telemetry.Dropped        `json:"dropped"`

	// Atom Connect: a gateway relays devices that have no network of their own.
	Node  string          `json:"node,omitempty"`
	Token string          `json:"token,omitempty"`
	Frame json.RawMessage `json:"frame,omitempty"`
}

func Handler() http.Handler {
	return http.HandlerFunc(serveWS)
}

func serveWS(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	caller := middleware.CallerFrom(ctx)

	// A browser sends its session cookie to any origin's socket, so only token callers skip the origin check...
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: caller.Token != nil,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	var device *models.Device
	var deviceID *int64
	var deviceUID string
	if caller.Token != nil && caller.Token.DeviceID != nil {
		d, err := middleware.Scoped[models.Device](ctx).Find(ctx, *caller.Token.DeviceID)
		if err != nil {
			_ = wsjson.Write(ctx, conn, map[string]any{
				"type":    "error",
				"message": "device not found",
			})
			return
		}
		device = &d
		deviceID = &d.ID
		deviceUID = d.UID
	}

	bus := services.From(ctx).Bus
	sub := bus.Register(caller.Team.ID, deviceID, deviceUID)
	appCtx := context.WithoutCancel(ctx)

	if device != nil {
		markDeviceOnline(appCtx, bus, device, true)
	}

	defer func() {
		wentOffline := bus.Unregister(sub)
		if wentOffline && device != nil {
			markDeviceOnline(appCtx, bus, device, false)
		}
	}()

	writeCh := make(chan any, 32)
	send := func(frame any) {
		select {
		case writeCh <- frame:
		default:
		}
	}

	connected := map[string]any{
		"type":      "connected",
		"client_id": sub.ID,
	}
	if device != nil {
		connected["device_id"] = device.ID
	}
	send(connected)

	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	write := func(payload any) bool {
		wCtx, wCancel := context.WithTimeout(connCtx, 10*time.Second)
		defer wCancel()

		return wsjson.Write(wCtx, conn, payload) == nil
	}
	go func() {
		writeLoop(connCtx, sub, caller, writeCh, write)
		cancel()
	}()

	gw := &gateway{caller: caller, nodes: map[string]*node{}, closeConn: cancel}
	defer gw.detachAll(appCtx, bus)

	var lastFrame atomic.Int64
	lastFrame.Store(time.Now().UnixNano())
	go keepAlive(connCtx, conn, device, &lastFrame, cancel)

	for {
		var frame clientFrame
		if err := wsjson.Read(connCtx, conn, &frame); err != nil {
			return
		}
		lastFrame.Store(time.Now().UnixNano())

		switch frame.Type {
		case "node.attach", "node.detach", "node.frame":
			gw.handle(connCtx, appCtx, bus, frame, send, write)
		default:
			traceFrame(appCtx, sub, device, frame, func(ctx context.Context) {
				handleFrame(ctx, bus, sub, caller, device, frame, send)
			})
		}
	}
}

// writeLoop sends what the bus delivers to sub, and anything queued on
// writeCh, until ctx ends or the caller loses access (it returns false), or
// a write fails (it returns true).
func writeLoop(
	ctx context.Context,
	sub *eventbus.Subscriber,
	caller middleware.Caller,
	writeCh <-chan any,
	writeFrame func(any) bool,
) (writeFailed bool) {
	recheck := time.NewTicker(services.From(ctx).StreamRecheck)
	defer recheck.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-recheck.C:
			if !caller.StillAuthorized(ctx) {
				return false
			}
		case frame := <-writeCh:
			if !writeFrame(frame) {
				return true
			}
		case ev := <-sub.Events:
			if !writeFrame(map[string]any{
				"type":  "event",
				"event": ev,
			}) {
				return true
			}
		case p := <-sub.Presence:
			if !writeFrame(map[string]any{
				"type":      "presence",
				"device_id": p.DeviceID,
				"uid":       p.UID,
				"online":    p.Online,
			}) {
				return true
			}
		case call := <-sub.Functions:
			if !writeFrame(map[string]any{
				"type":        "function.call",
				"call_id":     call.CallID,
				"name":        call.Name,
				"arg":         call.Arg,
				"traceparent": call.Traceparent,
			}) {
				return true
			}
		case upd := <-sub.OTAUpdates:
			if !writeFrame(map[string]any{
				"type":          "ota.update",
				"deployment_id": upd.DeploymentID,
				"version":       upd.Version,
				"url":           upd.URL,
				"sha256":        upd.SHA256,
				"size_bytes":    upd.SizeBytes,
				"traceparent":   upd.Traceparent,
			}) {
				return true
			}
		case <-sub.InfoRequests:
			if !writeFrame(map[string]any{"type": "device.info.request"}) {
				return true
			}
		case info := <-sub.Info:
			if !writeFrame(map[string]any{
				"type":       "device.info",
				"device_id":  info.DeviceID,
				"info":       info.Info,
				"updated_at": info.UpdatedAt,
			}) {
				return true
			}
		case st := <-sub.OTAStatus:
			if !writeFrame(map[string]any{
				"type":          "ota.status",
				"deployment_id": st.DeploymentID,
				"device_id":     st.DeviceID,
				"release_id":    st.ReleaseID,
				"status":        st.Status,
				"progress":      st.Progress,
				"error":         st.Error,
			}) {
				return true
			}
		}
	}
}

// gateway tracks the devices one socket relays (Atom Connect). Each node
// attaches with its own device token, from the gateway's team, and acts as
// that device: it is online as itself and its frames go through the same
// handling as a device's own socket, wrapped as
// {"type":"node.frame","node":id,"frame":{...}}.
type gateway struct {
	caller    middleware.Caller
	closeConn context.CancelFunc

	mu    sync.Mutex
	nodes map[string]*node
}

type node struct {
	caller middleware.Caller
	device *models.Device
	sub    *eventbus.Subscriber
	send   func(any)
	cancel context.CancelFunc

	// mu keeps a frame from marking the device online after detach has
	// marked it offline: a revocation detaches from another goroutine.
	mu   sync.Mutex
	gone bool
}

// maxNodesPerGateway bounds what one socket can attach; a Thread network
// this large would already be split across several gateways.
const maxNodesPerGateway = 64

func (g *gateway) handle(connCtx, appCtx context.Context, bus *eventbus.Hub, frame clientFrame, send func(any), write func(any) bool) {
	if g.caller.Token == nil || g.caller.Token.DeviceID == nil {
		send(errorFrame("only a device can relay nodes"))
		return
	}
	if frame.Node == "" {
		send(errorFrame("node is required"))
		return
	}

	switch frame.Type {
	case "node.attach":
		g.attach(connCtx, appCtx, bus, frame, send, write)

	case "node.detach":
		g.detach(appCtx, bus, frame.Node, nil)

	case "node.frame":
		g.mu.Lock()
		n, ok := g.nodes[frame.Node]
		g.mu.Unlock()
		if !ok {
			send(nodeError(frame.Node, "node is not attached"))
			return
		}
		var inner clientFrame
		if err := json.Unmarshal(frame.Frame, &inner); err != nil || inner.Type == "" {
			n.send(errorFrame("invalid frame"))
			return
		}
		if strings.HasPrefix(inner.Type, "node.") {
			n.send(errorFrame("nodes cannot attach nodes"))
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.gone {
			send(nodeError(frame.Node, "node is not attached"))
			return
		}
		traceFrame(appCtx, n.sub, n.device, inner, func(ctx context.Context) {
			handleFrame(ctx, bus, n.sub, n.caller, n.device, inner, n.send)
		})
	}
}

func (g *gateway) attach(connCtx, appCtx context.Context, bus *eventbus.Hub, frame clientFrame, send func(any), write func(any) bool) {
	id := frame.Node
	caller, err := middleware.TokenCaller(connCtx, frame.Token)
	if err != nil || caller.Token.Scope != models.TokenScopeDevice || caller.Token.DeviceID == nil {
		send(nodeError(id, "node token is not a valid device token"))
		return
	}
	if caller.Team.ID != g.caller.Team.ID {
		send(nodeError(id, "node belongs to another team"))
		return
	}
	device, err := model.Query[models.Device]().
		WhereEq("team_id", caller.Team.ID).
		WhereEq("id", *caller.Token.DeviceID).
		First(connCtx)
	if err != nil {
		send(nodeError(id, "device not found"))
		return
	}

	g.mu.Lock()
	existing, ok := g.nodes[id]
	var claimedBy string
	for other, n := range g.nodes {
		if other != id && n.device.ID == device.ID {
			claimedBy = other
		}
	}
	full := len(g.nodes) >= maxNodesPerGateway && !ok
	g.mu.Unlock()

	if ok && existing.device.ID == device.ID {
		// A node that reconnects to the gateway (after a reset, say)
		// attaches again; keep its session so it never flaps offline.
		if !write(attachedFrame(id, existing)) {
			g.closeConn()
		}
		return
	}
	if claimedBy != "" {
		send(nodeError(id, "device is already attached as node "+claimedBy))
		return
	}
	if full {
		send(nodeError(id, "too many nodes on this gateway"))
		return
	}
	if ok {
		g.detach(appCtx, bus, id, nil)
	}

	wrap := func(inner any) map[string]any {
		return map[string]any{"type": "node.frame", "node": id, "frame": inner}
	}
	nodeCtx, cancel := context.WithCancel(connCtx)
	n := &node{
		caller: caller,
		device: &device,
		sub:    bus.Register(caller.Team.ID, &device.ID, device.UID),
		send:   func(inner any) { send(wrap(inner)) },
		cancel: cancel,
	}
	markDeviceOnline(appCtx, bus, n.device, true)
	g.mu.Lock()
	g.nodes[id] = n
	g.mu.Unlock()

	// Written before the pump starts so the gateway hears node.attached
	// before any presence or call for the node.
	if !write(attachedFrame(id, n)) {
		g.closeConn()
		return
	}

	go func() {
		writeFailed := writeLoop(nodeCtx, n.sub, n.caller, nil, func(inner any) bool { return write(wrap(inner)) })
		switch {
		case writeFailed:
			// The socket is broken, not just this node.
			g.closeConn()
		case nodeCtx.Err() == nil:
			// The node's token was revoked: drop only this node.
			if g.detach(appCtx, bus, id, n) && !write(map[string]any{"type": "node.detached", "node": id}) {
				g.closeConn()
			}
		}
	}()
}

func attachedFrame(id string, n *node) map[string]any {
	return map[string]any{
		"type":      "node.attached",
		"node":      id,
		"device_id": n.device.ID,
		"client_id": n.sub.ID,
	}
}

// detach drops node id, and reports whether it did; when only is set, it
// drops id only if id still belongs to that node.
func (g *gateway) detach(ctx context.Context, bus *eventbus.Hub, id string, only *node) bool {
	g.mu.Lock()
	n, ok := g.nodes[id]
	if !ok || (only != nil && n != only) {
		g.mu.Unlock()
		return false
	}
	delete(g.nodes, id)
	g.mu.Unlock()

	n.cancel()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.gone = true
	if bus.Unregister(n.sub) {
		markDeviceOnline(ctx, bus, n.device, false)
	}
	return true
}

func (g *gateway) detachAll(ctx context.Context, bus *eventbus.Hub) {
	g.mu.Lock()
	ids := make([]string, 0, len(g.nodes))
	for id := range g.nodes {
		ids = append(ids, id)
	}
	g.mu.Unlock()
	for _, id := range ids {
		g.detach(ctx, bus, id, nil)
	}
}

func nodeError(id, message string) map[string]any {
	return map[string]any{
		"type":    "error",
		"node":    id,
		"message": message,
	}
}

// keepAlive pings a socket that has gone quiet and closes it when the ping goes unanswered.
// A device that loses power never closes its TCP connection, so without this the server
// would read from it forever and keep showing the device online.
func keepAlive(ctx context.Context, conn *websocket.Conn, device *models.Device, lastFrame *atomic.Int64, cancel context.CancelFunc) {
	idle := services.From(ctx).SocketIdle
	tick := time.NewTicker(idle / 3)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if time.Since(time.Unix(0, lastFrame.Load())) < idle {
			continue
		}

		pingCtx, pingCancel := context.WithTimeout(ctx, idle)
		err := conn.Ping(pingCtx)
		pingCancel()
		if err != nil {
			if ctx.Err() == nil && device != nil {
				slog.InfoContext(ctx, "device stopped answering pings", "device.id", device.ID, "device.name", device.Name)
			}
			cancel()
			return
		}
		lastFrame.Store(time.Now().UnixNano())
	}
}

// traceFrame gives each frame a trace of its own. The frames arrive inside
// one HTTP request that lasts as long as the connection, and without this
// every query they run would pile up under that hours-long span. Pings and
// telemetry come every few seconds and only add noise, so they stay out.
func traceFrame(ctx context.Context, sub *eventbus.Subscriber, device *models.Device, frame clientFrame, handle func(context.Context)) {
	if frame.Type == "ping" || frame.Type == "telemetry" {
		handle(ctx)
		return
	}

	attrs := []any{"ws.client_id", sub.ID}
	if device != nil {
		attrs = append(attrs, "device.id", device.ID, "device.name", device.Name)
	}
	ctx, span := tracing.Start(trace.ContextWithSpanContext(ctx, trace.SpanContext{}), "ws "+frame.Type, attrs...)
	defer span.End()
	handle(ctx)
}

func handleFrame(
	ctx context.Context,
	bus *eventbus.Hub,
	sub *eventbus.Subscriber,
	caller middleware.Caller,
	device *models.Device,
	frame clientFrame,
	send func(any),
) {
	switch frame.Type {
	case "ping":
		send(map[string]any{"type": "pong"})

	case "subscribe":
		bus.Subscribe(sub, frame.Prefix, frame.Fleet)

	case "unsubscribe":
		bus.Unsubscribe(sub, frame.Prefix)

	case "publish":
		if frame.Name == "" {
			send(errorFrame("event name is required"))
			return
		}

		fleet := frame.Fleet
		sourceName := caller.Name()
		var sourceDeviceID *int64
		if device != nil {
			sourceDeviceID = &device.ID
			sourceName = device.Name
			if fleet == "" {
				fleet = device.Fleet
			}
		}

		_, err := actions.PublishEvent(ctx, actions.PublishEventInput{
			TeamID:         caller.Team.ID,
			Name:           frame.Name,
			Data:           decodeEventData(frame.Data),
			SourceDeviceID: sourceDeviceID,
			SourceName:     sourceName,
			Fleet:          fleet,
			Private:        frame.Private,
		})
		if err != nil {
			send(errorFrame("failed to publish event"))
		}

	case "device.hello":
		if device == nil {
			send(errorFrame("device.hello requires a device-scoped token"))
			return
		}

		now := date.Now(ctx)
		updates := db.Values{
			"online":       true,
			"last_seen_at": &now,
		}
		if frame.FirmwareVersion != "" {
			updates["firmware_version"] = frame.FirmwareVersion
		}
		if frame.Functions != nil {
			encoded, err := json.Marshal(frame.Functions)
			if err == nil {
				updates["functions_json"] = string(encoded)
			}
		}

		if err := model.Update(ctx, device, updates); err != nil {
			send(errorFrame("failed to update device state"))
			return
		}

		for k, v := range frame.Variables {
			if k == "" {
				continue
			}
			_, _ = actions.UpsertVariable(ctx, device.ID, k, v)
		}

		bus.BroadcastPresence(eventbus.PresenceEvent{
			TeamID:   device.TeamID,
			DeviceID: device.ID,
			UID:      device.UID,
			Online:   true,
		})

		_ = actions.RecordDeviceInfo(ctx, bus, device, frame.Info)

		actions.HandleDeviceHelloOTA(ctx, device, frame.FirmwareVersion)

	case "device.info":
		if device == nil {
			send(errorFrame("device.info requires a device-scoped token"))
			return
		}
		if err := actions.RecordDeviceInfo(ctx, bus, device, frame.Info); err != nil {
			send(errorFrame("failed to save device info"))
		}

	case "ota.status":
		if device == nil {
			send(errorFrame("ota.status requires a device-scoped token"))
			return
		}
		if frame.DeploymentID <= 0 {
			send(errorFrame("deployment_id is required"))
			return
		}
		if _, err := actions.UpdateOTADeploymentStatus(ctx, caller.Team.ID, frame.DeploymentID, device, frame.Status, frame.Progress, frame.Error); err != nil {
			send(errorFrame("failed to update ota status"))
		}

	case "variable.set":
		if device == nil {
			send(errorFrame("variable.set requires a device-scoped token"))
			return
		}
		if frame.Key == "" {
			send(errorFrame("variable key is required"))
			return
		}
		if _, err := actions.UpsertVariable(ctx, device.ID, frame.Key, frame.Value); err != nil {
			send(errorFrame("failed to save variable"))
		}

	case "telemetry":
		if device == nil {
			send(errorFrame("telemetry requires a device-scoped token"))
			return
		}
		batch := telemetry.DeviceBatch{
			Now:     frame.Now,
			Spans:   frame.Spans,
			Logs:    frame.Logs,
			Records: frame.Records,
			Dropped: frame.Dropped,
		}
		receivedAt := time.Now()
		services.From(ctx).Telemetry.ExportDevice(*device, batch, receivedAt)
		if err := actions.RecordDeviceTelemetry(ctx, *device, batch, receivedAt); err != nil {
			slog.ErrorContext(ctx, "storing device telemetry failed", "device.id", device.ID, "error", err)
		}
		_ = actions.RecordDeviceInfo(ctx, bus, device, latestSys(frame.Records))

	case "function.result":
		if frame.CallID == "" {
			send(errorFrame("call_id is required"))
			return
		}
		bus.ResolveFunctionCall(sub, eventbus.FunctionResult{
			CallID:      frame.CallID,
			ReturnValue: frame.ReturnValue,
			Error:       frame.Error,
		})

	default:
		send(errorFrame("unknown frame type"))
	}
}

func markDeviceOnline(ctx context.Context, bus *eventbus.Hub, device *models.Device, online bool) {
	now := date.Now(ctx)
	err := model.Update(ctx, device, db.Values{
		"online":       online,
		"last_seen_at": &now,
	})
	var notFound *db.NotFoundError
	if err != nil && !errors.As(err, &notFound) {
		return
	}

	device.Online = online
	device.LastSeenAt = &now
	bus.BroadcastPresence(eventbus.PresenceEvent{
		TeamID:   device.TeamID,
		DeviceID: device.ID,
		UID:      device.UID,
		Online:   online,
	})
}

// latestSys returns the newest "sys" sample in a telemetry frame, the one
// the console shows as the device's current memory, signal, and uptime.
func latestSys(records []telemetry.DeviceRecord) map[string]any {
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].Channel != "sys" {
			continue
		}
		fields := make(map[string]any, len(records[i].Fields))
		for k, v := range records[i].Fields {
			if v != nil {
				fields[k] = *v
			}
		}
		return fields
	}
	return nil
}

func decodeEventData(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}

	return string(raw)
}

func errorFrame(message string) map[string]any {
	return map[string]any{
		"type":    "error",
		"message": message,
	}
}
