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
	Traceparent  string `json:"traceparent,omitempty"`
}

type OTAStatusEvent struct {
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
	TeamID    int64          `json:"-"`
	DeviceID  int64          `json:"device_id"`
	Info      map[string]any `json:"info"`
	UpdatedAt time.Time      `json:"updated_at"`
}

type Subscriber struct {
	ID         string
	Events     chan models.DeviceEvent
	Presence   chan PresenceEvent
	Functions  chan FunctionCall
	OTAUpdates chan OTAUpdate
	OTAStatus  chan OTAStatusEvent
	Info       chan InfoEvent
	// InfoRequests asks a device connection to report its info now.
	InfoRequests chan struct{}

	teamID    int64
	deviceID  *int64
	deviceUID string

	mu   sync.RWMutex
	subs map[string]string
}

func (s *Subscriber) DeviceID() *int64 {
	return s.deviceID
}

func (s *Subscriber) DeviceUID() string {
	return s.deviceUID
}

// observes keeps a device's connection from watching the rest of its team's fleet.
func (s *Subscriber) observes(deviceID int64) bool {
	return s.deviceID == nil || *s.deviceID == deviceID
}

func (s *Subscriber) matches(ev models.DeviceEvent) bool {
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

type Hub struct {
	mu           sync.RWMutex
	subscribers  map[string]*Subscriber
	deviceConns  map[int64]map[string]*Subscriber
	pendingCalls map[string]pendingCall
}

func New() *Hub {
	return &Hub{
		subscribers:  make(map[string]*Subscriber),
		deviceConns:  make(map[int64]map[string]*Subscriber),
		pendingCalls: make(map[string]pendingCall),
	}
}

func (h *Hub) Register(teamID int64, deviceID *int64, deviceUID string) *Subscriber {
	sub := &Subscriber{
		ID:           randomID("cli_"),
		Events:       make(chan models.DeviceEvent, 64),
		Presence:     make(chan PresenceEvent, 32),
		Functions:    make(chan FunctionCall, 16),
		OTAUpdates:   make(chan OTAUpdate, 16),
		OTAStatus:    make(chan OTAStatusEvent, 32),
		Info:         make(chan InfoEvent, 16),
		InfoRequests: make(chan struct{}, 1),
		teamID:       teamID,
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
		if !s.observes(p.DeviceID) {
			continue
		}
		select {
		case s.Presence <- p:
		default:
		}
	}
}

func (h *Hub) SendOTAUpdate(deviceID int64, upd OTAUpdate) bool {
	h.mu.RLock()
	conns := h.deviceConns[deviceID]
	targets := make([]*Subscriber, 0, len(conns))
	for _, s := range conns {
		targets = append(targets, s)
	}
	h.mu.RUnlock()

	sent := false
	for _, s := range targets {
		select {
		case s.OTAUpdates <- upd:
			sent = true
		default:
		}
	}

	return sent
}

func (h *Hub) BroadcastOTAStatus(st OTAStatusEvent) {
	for _, s := range h.teamSubscribers(st.TeamID) {
		if !s.observes(st.DeviceID) {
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
		if s.deviceID != nil {
			continue
		}
		select {
		case s.Info <- ev:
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
