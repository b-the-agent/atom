package eventbus

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"go.laravel.com/tracing"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"app/models"
)

var (
	ErrDeviceOffline   = errors.New("device is offline")
	ErrFunctionTimeout = errors.New("function invocation timed out")
)

type PresenceEvent struct {
	Fleet    string `json:"-"`
	TeamID   int64  `json:"-"`
	DeviceID int64  `json:"device_id"`
	UID      string `json:"uid"`
	Online   bool   `json:"online"`
}

type FunctionCall struct {
	CallID      string `json:"call_id"`
	Name        string `json:"name"`
	Arg         string `json:"arg"`
	Traceparent string `json:"traceparent,omitempty"`
}

type FunctionResult struct {
	CallID      string `json:"call_id"`
	ReturnValue any    `json:"return_value"`
	Error       string `json:"error,omitempty"`
}

type OTAUpdate struct {
	DeploymentID int64  `json:"deployment_id"`
	Version      string `json:"version"`
	URL          string `json:"url"`
	SHA256       string `json:"sha256"`
	SizeBytes    int64  `json:"size_bytes"`
	Force        bool   `json:"force"`
	Traceparent  string `json:"traceparent,omitempty"`
	// Apply asks the device to install the staged update DeploymentID now
	// instead of offering a new one.
	Apply bool `json:"-"`
}

type OTAStatusEvent struct {
	Fleet        string `json:"-"`
	TeamID       int64  `json:"-"`
	DeploymentID int64  `json:"deployment_id"`
	DeviceID     int64  `json:"device_id"`
	ReleaseID    int64  `json:"release_id"`
	Status       string `json:"status"`
	Progress     int    `json:"progress"`
	Error        string `json:"error"`
}

// InfoEvent carries a device's merged info after it reports something new.
type InfoEvent struct {
	Fleet     string         `json:"-"`
	TeamID    int64          `json:"-"`
	DeviceID  int64          `json:"device_id"`
	Info      map[string]any `json:"info"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// Reply is a device's answer to a Request, such as variable.value.
type Reply struct {
	Value any
	Error string
}

// DeviceUpdate carries what changed about a device for open consoles: new
// variable values, and after a device.hello its functions and components.
// Nil fields did not change.
type DeviceUpdate struct {
	Fleet      string                   `json:"-"`
	TeamID     int64                    `json:"-"`
	DeviceID   int64                    `json:"device_id"`
	Variables  map[string]any           `json:"variables,omitempty"`
	Functions  []string                 `json:"functions,omitempty"`
	Components []models.DeviceComponent `json:"components,omitempty"`
	// Screen is a screen whose spec, revision or panel changed.
	Screen *models.DeviceScreen `json:"screen,omitempty"`
}

type Subscriber struct {
	ID         string
	Events     chan models.DeviceEvent
	Presence   chan PresenceEvent
	Functions  chan FunctionCall
	OTAUpdates chan OTAUpdate
	OTAStatus  chan OTAStatusEvent
	Info       chan InfoEvent
	Updates    chan DeviceUpdate
	// InfoRequests asks a device connection to report its info now.
	InfoRequests chan struct{}

	// Frames carries any other server-to-device frame, written as is.
	Frames chan map[string]any
	// Disconnect asks a device connection to close; see DisconnectDevice.
	Disconnect chan struct{}

	teamID    int64
	deviceID  *int64
	deviceUID string
	// fleet confines a fleet-bound token's subscriber to one fleet.
	fleet string

	mu   sync.RWMutex
	subs map[string]string
}

func (s *Subscriber) DeviceID() *int64 {
	return s.deviceID
}

func (s *Subscriber) DeviceUID() string {
	return s.deviceUID
}

// observes keeps a device's connection from watching the rest of its team,
// and a fleet-bound subscriber from watching other fleets.
func (s *Subscriber) observes(deviceID int64, fleet string) bool {
	if s.fleet != "" && s.fleet != fleet {
		return false
	}

	return s.deviceID == nil || *s.deviceID == deviceID
}

func (s *Subscriber) matches(ev models.DeviceEvent) bool {
	// A fleet-confined device still hears events published to the whole team.
	if s.fleet != "" && ev.Fleet != s.fleet && (s.deviceID == nil || ev.Fleet != "") {
		return false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	for prefix, fleet := range s.subs {
		if fleet != "" && ev.Fleet != fleet {
			continue
		}
		if MatchPrefix(prefix, ev.Name) {
			return true
		}
	}

	return false
}

func MatchPrefix(prefix, name string) bool {
	if prefix == "" || prefix == "*" {
		return true
	}

	return strings.HasPrefix(name, prefix)
}

type pendingCall struct {
	target *Subscriber
	result chan FunctionResult
}

type pendingRequest struct {
	target *Subscriber
	reply  chan Reply
}

type Hub struct {
	mu              sync.RWMutex
	subscribers     map[string]*Subscriber
	deviceConns     map[int64]map[string]*Subscriber
	pendingCalls    map[string]pendingCall
	pendingRequests map[string]pendingRequest
}

func New() *Hub {
	return &Hub{
		subscribers:     make(map[string]*Subscriber),
		deviceConns:     make(map[int64]map[string]*Subscriber),
		pendingCalls:    make(map[string]pendingCall),
		pendingRequests: make(map[string]pendingRequest),
	}
}

// Register adds a subscriber for a team. A non-empty fleet confines it to that
// fleet, for fleet-bound tokens.
func (h *Hub) Register(teamID int64, fleet string, deviceID *int64, deviceUID string) *Subscriber {
	sub := &Subscriber{
		ID:           randomID("cli_"),
		Events:       make(chan models.DeviceEvent, 64),
		Presence:     make(chan PresenceEvent, 32),
		Functions:    make(chan FunctionCall, 16),
		OTAUpdates:   make(chan OTAUpdate, 16),
		OTAStatus:    make(chan OTAStatusEvent, 32),
		Info:         make(chan InfoEvent, 16),
		Updates:      make(chan DeviceUpdate, 64),
		InfoRequests: make(chan struct{}, 1),
		Frames:       make(chan map[string]any, 32),
		Disconnect:   make(chan struct{}, 1),
		teamID:       teamID,
		fleet:        fleet,
		deviceID:     deviceID,
		deviceUID:    deviceUID,
		subs:         make(map[string]string),
	}

	h.mu.Lock()
	h.subscribers[sub.ID] = sub
	if deviceID != nil {
		if h.deviceConns[*deviceID] == nil {
			h.deviceConns[*deviceID] = make(map[string]*Subscriber)
		}
		h.deviceConns[*deviceID][sub.ID] = sub
	}
	h.mu.Unlock()

	return sub
}

func (h *Hub) Unregister(sub *Subscriber) (wentOffline bool) {
	h.mu.Lock()
	delete(h.subscribers, sub.ID)
	if sub.deviceID != nil {
		conns := h.deviceConns[*sub.deviceID]
		delete(conns, sub.ID)
		if len(conns) == 0 {
			delete(h.deviceConns, *sub.deviceID)
			wentOffline = true
		}
	}
	h.mu.Unlock()

	return wentOffline
}

func (h *Hub) Subscribe(sub *Subscriber, prefix, fleet string) {
	if sub.fleet != "" {
		fleet = sub.fleet
	}
	sub.mu.Lock()
	sub.subs[prefix] = fleet
	sub.mu.Unlock()
}

func (h *Hub) Unsubscribe(sub *Subscriber, prefix string) {
	sub.mu.Lock()
	delete(sub.subs, prefix)
	sub.mu.Unlock()
}

func (h *Hub) Publish(ev models.DeviceEvent) {
	for _, s := range h.teamSubscribers(ev.TeamID) {
		if !s.matches(ev) {
			continue
		}
		select {
		case s.Events <- ev:
		default:
		}
	}
}

func (h *Hub) BroadcastPresence(p PresenceEvent) {
	for _, s := range h.teamSubscribers(p.TeamID) {
		if !s.observes(p.DeviceID, p.Fleet) {
			continue
		}
		select {
		case s.Presence <- p:
		default:
		}
	}
}

func (h *Hub) SendOTAUpdate(deviceID int64, upd OTAUpdate) bool {
	sent := false
	for _, s := range h.deviceTargets(deviceID) {
		select {
		case s.OTAUpdates <- upd:
			sent = true
		default:
		}
	}

	return sent
}

func (h *Hub) SendOTAApply(deviceID, deploymentID int64) bool {
	return h.SendOTAUpdate(deviceID, OTAUpdate{DeploymentID: deploymentID, Apply: true})
}

func (h *Hub) BroadcastOTAStatus(st OTAStatusEvent) {
	for _, s := range h.teamSubscribers(st.TeamID) {
		if !s.observes(st.DeviceID, st.Fleet) {
			continue
		}
		select {
		case s.OTAStatus <- st:
		default:
		}
	}
}

// BroadcastInfo reaches people watching the team, not device connections,
// which have no use for their own info echoed back.
func (h *Hub) BroadcastInfo(ev InfoEvent) {
	for _, s := range h.teamSubscribers(ev.TeamID) {
		if s.deviceID != nil || (s.fleet != "" && s.fleet != ev.Fleet) {
			continue
		}
		select {
		case s.Info <- ev:
		default:
		}
	}
}

// BroadcastDeviceUpdate reaches people watching the team, like BroadcastInfo.
func (h *Hub) BroadcastDeviceUpdate(update DeviceUpdate) {
	for _, s := range h.teamSubscribers(update.TeamID) {
		if s.deviceID != nil || (s.fleet != "" && s.fleet != update.Fleet) {
			continue
		}
		select {
		case s.Updates <- update:
		default:
		}
	}
}

// RequestInfo asks every connection of a device to send a device.info
// frame. It reports false when the device has no connection.
func (h *Hub) RequestInfo(deviceID int64) bool {
	h.mu.RLock()
	conns := h.deviceConns[deviceID]
	targets := make([]*Subscriber, 0, len(conns))
	for _, s := range conns {
		targets = append(targets, s)
	}
	h.mu.RUnlock()

	for _, s := range targets {
		select {
		case s.InfoRequests <- struct{}{}:
		default:
		}
	}

	return len(targets) > 0
}

// SendToDevice delivers frame to every connection of the device and reports
// whether any took it.
func (h *Hub) SendToDevice(deviceID int64, frame map[string]any) bool {
	sent := false
	for _, s := range h.deviceTargets(deviceID) {
		select {
		case s.Frames <- frame:
			sent = true
		default:
		}
	}

	return sent
}

// Request sends frame with a new request_id to one of the device's
// connections and waits for ResolveRequest with that id.
func (h *Hub) Request(ctx context.Context, deviceID int64, frame map[string]any, timeout time.Duration) (Reply, error) {
	targets := h.deviceTargets(deviceID)
	if len(targets) == 0 {
		return Reply{}, ErrDeviceOffline
	}
	target := targets[0]

	requestID := randomID("req_")
	replyCh := make(chan Reply, 1)
	h.mu.Lock()
	h.pendingRequests[requestID] = pendingRequest{target: target, reply: replyCh}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.pendingRequests, requestID)
		h.mu.Unlock()
	}()

	out := make(map[string]any, len(frame)+1)
	for k, v := range frame {
		out[k] = v
	}
	out["request_id"] = requestID

	select {
	case target.Frames <- out:
	case <-ctx.Done():
		return Reply{}, ctx.Err()
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case reply := <-replyCh:
		return reply, nil
	case <-timer.C:
		return Reply{}, ErrFunctionTimeout
	case <-ctx.Done():
		return Reply{}, ctx.Err()
	}
}

// ResolveRequest delivers a reply only from the connection the request was sent to.
func (h *Hub) ResolveRequest(from *Subscriber, requestID string, reply Reply) bool {
	h.mu.RLock()
	req, ok := h.pendingRequests[requestID]
	h.mu.RUnlock()
	if !ok || req.target != from {
		return false
	}

	select {
	case req.reply <- reply:
		return true
	default:
		return false
	}
}

func (h *Hub) deviceTargets(deviceID int64) []*Subscriber {
	h.mu.RLock()
	defer h.mu.RUnlock()

	targets := make([]*Subscriber, 0, len(h.deviceConns[deviceID]))
	for _, s := range h.deviceConns[deviceID] {
		targets = append(targets, s)
	}

	return targets
}

// DisconnectDevice closes a device's live connections, so it reconnects as
// what its record now says, such as after moving to another fleet.
func (h *Hub) DisconnectDevice(deviceID int64) {
	for _, s := range h.deviceTargets(deviceID) {
		select {
		case s.Disconnect <- struct{}{}:
		default:
		}
	}
}

func (h *Hub) IsDeviceOnline(deviceID int64) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	return len(h.deviceConns[deviceID]) > 0
}

func (h *Hub) CallFunction(ctx context.Context, deviceID int64, name, arg string, timeout time.Duration) (res FunctionResult, err error) {
	ctx, span := tracing.Start(ctx, "invoke function "+name, "device.id", deviceID, "function.name", name)
	defer func() {
		if err != nil {
			span.SetStatus(codes.Error, err.Error())
		} else if res.Error != "" {
			span.SetStatus(codes.Error, res.Error)
		}
		span.End()
	}()

	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	h.mu.Lock()
	var target *Subscriber
	for _, s := range h.deviceConns[deviceID] {
		target = s
		break
	}
	if target == nil {
		h.mu.Unlock()
		return FunctionResult{}, ErrDeviceOffline
	}

	callID := randomID("call_")
	respCh := make(chan FunctionResult, 1)
	h.pendingCalls[callID] = pendingCall{target: target, result: respCh}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.pendingCalls, callID)
		h.mu.Unlock()
	}()

	call := FunctionCall{
		CallID:      callID,
		Name:        name,
		Arg:         arg,
		Traceparent: Traceparent(ctx),
	}

	select {
	case target.Functions <- call:
	case <-ctx.Done():
		return FunctionResult{}, ctx.Err()
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case res := <-respCh:
		return res, nil
	case <-timer.C:
		return FunctionResult{CallID: callID}, ErrFunctionTimeout
	case <-ctx.Done():
		return FunctionResult{CallID: callID}, ctx.Err()
	}
}

// ResolveFunctionCall delivers a result only from the connection the call was sent to.
func (h *Hub) ResolveFunctionCall(from *Subscriber, res FunctionResult) bool {
	h.mu.RLock()
	call, ok := h.pendingCalls[res.CallID]
	h.mu.RUnlock()
	if !ok || call.target != from {
		return false
	}

	select {
	case call.result <- res:
		return true
	default:
		return false
	}
}

func (h *Hub) teamSubscribers(teamID int64) []*Subscriber {
	h.mu.RLock()
	defer h.mu.RUnlock()

	subs := make([]*Subscriber, 0, len(h.subscribers))
	for _, s := range h.subscribers {
		if s.teamID == teamID {
			subs = append(subs, s)
		}
	}

	return subs
}

func randomID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])

	return prefix + hex.EncodeToString(b[:])
}

// Traceparent is the W3C trace context of the span in ctx, sent to a device
// with a function call or OTA update so the device's span joins the trace.
func Traceparent(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}

	return "00-" + sc.TraceID().String() + "-" + sc.SpanID().String() + "-" + sc.TraceFlags().String()
}
