package actions

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	jsonpatch "github.com/evanphx/json-patch/v5"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"golang.org/x/image/draw"

	"app/eventbus"
	"app/models"
	"app/services"
	"app/uipreview"
)

// UIEventName is the Atom event a device publishes for each interaction an
// agent should hear: everything inside a generative region, and emit actions.
const UIEventName = SystemEventPrefix + "ui/event"

var (
	ErrScreenRevision = errors.New("the screen changed since that revision")
	ErrScreenOffline  = errors.New("the device is offline; pass pin: true to keep this spec until it reconnects")
)

// SpecError lists why a spec was refused.
type SpecError struct {
	Problems []string
}

func (e *SpecError) Error() string { return "invalid spec: " + strings.Join(e.Problems, "; ") }

// screenLocks serializes changes to one screen, since each reads the stored
// spec, changes it and bumps the revision.
var screenLocks sync.Map

func lockScreen(id int64) func() {
	mu, _ := screenLocks.LoadOrStore(id, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

// ScreenDisplay is the preview display for a stored screen.
func ScreenDisplay(s models.DeviceScreen) uipreview.Display {
	i := s.Info.V
	return uipreview.Display{ID: s.Display, Width: i.Width, Height: i.Height, Depth: i.Depth, Touch: i.Touch, Keys: i.Keys, Kind: i.Kind}
}

// FindScreen finds a device's screen by display id.
func FindScreen(ctx context.Context, deviceID int64, display string) (models.DeviceScreen, error) {
	return model.Query[models.DeviceScreen]().WhereEq("device_id", deviceID).WhereEq("display", display).First(ctx)
}

// MaxScreensPerDevice bounds the screens one device can report.
const MaxScreensPerDevice = 8

var screenID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)

// ScreenHello records a ui.hello and returns the frame that brings the device
// up to date, if any: a pinned spec the device is not showing.
func ScreenHello(ctx context.Context, device models.Device, display string, info models.ScreenInfo, spec json.RawMessage, revision int) (map[string]any, error) {
	if display == "" {
		display = "main"
	}
	if !screenID.MatchString(display) {
		return nil, errors.New("a display id is 1 to 32 letters, digits, _ . or -")
	}
	if len(spec) == 0 || !json.Valid(spec) || len(spec) > uipreview.MaxSpecBytes {
		spec = json.RawMessage("{}")
	}
	screen, err := FindScreen(ctx, device.ID, display)
	var notFound *db.NotFoundError
	if errors.As(err, &notFound) {
		count, err := model.Query[models.DeviceScreen]().WhereEq("device_id", device.ID).Count(ctx)
		if err != nil {
			return nil, err
		}
		if count >= MaxScreensPerDevice {
			return nil, fmt.Errorf("a device has at most %d screens", MaxScreensPerDevice)
		}
		screen = models.DeviceScreen{
			TeamID:         device.TeamID,
			DeviceID:       device.ID,
			Display:        display,
			Info:           db.NewJSON(info),
			Spec:           db.NewJSON(spec),
			LocalSpec:      db.NewJSON(spec),
			Revision:       revision,
			DeviceRevision: revision,
		}
		if err := model.Create(ctx, &screen); err != nil {
			return nil, err
		}
		broadcastScreen(ctx, device, screen)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	unlock := lockScreen(screen.ID)
	defer unlock()
	// An update may have committed since the lookup above; decide from the stored row.
	if screen, err = model.Query[models.DeviceScreen]().Find(ctx, screen.ID); err != nil {
		return nil, err
	}
	values := db.Values{"info_json": db.NewJSON(info), "device_revision": revision, "error": ""}
	if revision == 0 {
		values["local_spec_json"] = db.NewJSON(spec)
	}
	var reply map[string]any
	if screen.Pinned {
		if revision != screen.Revision || !sameJSON(spec, screen.Spec.V) {
			reply = map[string]any{"type": "ui.render", "display": display, "spec": screen.Spec.V, "revision": screen.Revision}
		}
	} else {
		// Without a pin the device's own spec wins: it rebooted into the
		// firmware's, or kept what it last applied.
		values["spec_json"] = db.NewJSON(spec)
		values["revision"] = revision
	}
	if err := model.Update(ctx, &screen, values); err != nil {
		return nil, err
	}
	broadcastScreen(ctx, device, screen)
	return reply, nil
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	ea, _ := json.Marshal(x)
	eb, _ := json.Marshal(y)
	return string(ea) == string(eb)
}

// ScreenChange replaces a screen's spec (Spec) or patches it (Ops, RFC 6902).
type ScreenChange struct {
	Spec     json.RawMessage
	Ops      json.RawMessage
	Revision *int
	Pin      *bool
}

// ScreenResult is a changed screen, what the preview renderer noticed, and
// whether the device applied it.
type ScreenResult struct {
	Screen      models.DeviceScreen `json:"screen"`
	Warnings    []string            `json:"warnings"`
	Delivered   bool                `json:"delivered"`
	DeviceError string              `json:"device_error,omitempty"`
}

// UpdateScreen checks and stores a new spec for a screen and sends it to the
// device, waiting up to a few seconds for the device to apply it.
func UpdateScreen(ctx context.Context, device models.Device, screen models.DeviceScreen, change ScreenChange) (ScreenResult, error) {
	bus := services.From(ctx).Bus
	online := bus.IsDeviceOnline(device.ID)
	// The device's socket records ui.state and ui.hello under the screen's lock, so the lock
	// covers only the commit: waiting for the ack while holding it would hold up the ack.
	screen, next, warnings, err := commitScreenChange(ctx, screen, change, online)
	if err != nil {
		return ScreenResult{}, err
	}
	revision := screen.Revision
	result := ScreenResult{Warnings: warnings, Screen: screen}
	if online {
		frame := map[string]any{"type": "ui.render", "display": screen.Display, "spec": next, "revision": revision}
		if len(change.Ops) > 0 {
			frame = map[string]any{"type": "ui.patch", "display": screen.Display, "ops": change.Ops, "revision": revision}
		}
		deviceErr := deliverScreen(ctx, bus, device.ID, frame)
		if deviceErr != "" && frame["type"] == "ui.patch" && currentRevision(ctx, screen.ID) == revision {
			// The device missed a change or its copy differs: send the whole spec.
			frame = map[string]any{"type": "ui.render", "display": screen.Display, "spec": next, "revision": revision}
			deviceErr = deliverScreen(ctx, bus, device.ID, frame)
		}
		result.Delivered = deviceErr == ""
		result.DeviceError = deviceErr
		result.Screen = settleScreen(ctx, screen, revision, deviceErr)
	}
	broadcastScreen(ctx, device, result.Screen)
	return result, nil
}

// commitScreenChange checks a change against the stored screen and stores it as the next
// revision.
func commitScreenChange(ctx context.Context, screen models.DeviceScreen, change ScreenChange, online bool) (models.DeviceScreen, json.RawMessage, []string, error) {
	unlock := lockScreen(screen.ID)
	defer unlock()
	screen, err := model.Query[models.DeviceScreen]().Find(ctx, screen.ID)
	if err != nil {
		return screen, nil, nil, err
	}
	if change.Revision != nil && *change.Revision != screen.Revision {
		return screen, nil, nil, fmt.Errorf("%w: it is at revision %d", ErrScreenRevision, screen.Revision)
	}

	next := change.Spec
	if len(change.Ops) > 0 {
		if len(change.Ops) > uipreview.MaxSpecBytes {
			return screen, nil, nil, &SpecError{Problems: []string{fmt.Sprintf("ops are %d bytes; send at most %d, or the whole spec", len(change.Ops), uipreview.MaxSpecBytes)}}
		}
		patch, err := jsonpatch.DecodePatch(change.Ops)
		if err != nil {
			return screen, nil, nil, &SpecError{Problems: []string{"ops must be an RFC 6902 JSON Patch array: " + err.Error()}}
		}
		// Unlimited copies could double the spec with each op before CheckSpec sees its size.
		opts := jsonpatch.NewApplyOptions()
		opts.AccumulatedCopySizeLimit = uipreview.MaxSpecBytes
		next, err = patch.ApplyWithOptions(screen.Spec.V, opts)
		if err != nil {
			return screen, nil, nil, &SpecError{Problems: []string{"patch does not apply to revision " + fmt.Sprint(screen.Revision) + ": " + err.Error()}}
		}
	}
	warnings, err := CheckScreenSpec(ctx, next, ScreenDisplay(screen))
	if err != nil {
		return screen, nil, nil, err
	}

	pinned := screen.Pinned
	if change.Pin != nil {
		pinned = *change.Pin
	}
	if !online && !pinned {
		return screen, nil, nil, ErrScreenOffline
	}
	err = model.Update(ctx, &screen, db.Values{"spec_json": db.NewJSON(next), "revision": screen.Revision + 1, "pinned": pinned})
	return screen, next, warnings, err
}

// ResetScreen drops Atom's spec and has the device show its firmware's again.
func ResetScreen(ctx context.Context, device models.Device, screen models.DeviceScreen) (ScreenResult, error) {
	unlock := lockScreen(screen.ID)
	screen, err := model.Query[models.DeviceScreen]().Find(ctx, screen.ID)
	if err != nil {
		unlock()
		return ScreenResult{}, err
	}
	revision := screen.Revision + 1
	err = model.Update(ctx, &screen, db.Values{"spec_json": screen.LocalSpec, "revision": revision, "pinned": false})
	unlock()
	if err != nil {
		return ScreenResult{}, err
	}
	result := ScreenResult{Warnings: []string{}, Screen: screen}
	bus := services.From(ctx).Bus
	if bus.IsDeviceOnline(device.ID) {
		result.DeviceError = deliverScreen(ctx, bus, device.ID, map[string]any{"type": "ui.reset", "display": screen.Display, "revision": revision})
		result.Delivered = result.DeviceError == ""
		result.Screen = settleScreen(ctx, screen, revision, result.DeviceError)
	}
	broadcastScreen(ctx, device, result.Screen)
	return result, nil
}

func currentRevision(ctx context.Context, id int64) int {
	screen, err := model.Query[models.DeviceScreen]().Find(ctx, id)
	if err != nil {
		return -1
	}
	return screen.Revision
}

// settleScreen records how the device answered revision, unless a newer change has
// replaced it since, and returns the screen as stored.
func settleScreen(ctx context.Context, screen models.DeviceScreen, revision int, deviceErr string) models.DeviceScreen {
	unlock := lockScreen(screen.ID)
	defer unlock()
	fresh, err := model.Query[models.DeviceScreen]().Find(ctx, screen.ID)
	if err != nil {
		return screen
	}
	if fresh.Revision != revision {
		return fresh
	}
	values := db.Values{"error": deviceErr}
	if deviceErr == "" {
		values["device_revision"] = revision
	}
	_ = model.Update(ctx, &fresh, values)
	return fresh
}

func deliverScreen(ctx context.Context, bus *eventbus.Hub, deviceID int64, frame map[string]any) string {
	reply, err := bus.Request(ctx, deviceID, frame, 5*time.Second)
	if err != nil {
		return "the device did not confirm the change: " + err.Error()
	}
	return reply.Error
}

// CheckScreenSpec refuses a spec with structural problems and returns what
// the renderer warns about when drawing it on display.
func CheckScreenSpec(ctx context.Context, spec json.RawMessage, display uipreview.Display) ([]string, error) {
	errs, warnings := uipreview.CheckSpec(spec)
	if len(errs) > 0 {
		return nil, &SpecError{Problems: errs}
	}
	if !display.Valid() {
		return warnings, nil
	}
	res, err := uipreview.Render(ctx, spec, display, nil)
	if errors.Is(err, uipreview.ErrSpec) {
		return nil, &SpecError{Problems: []string{err.Error()}}
	}
	if err != nil {
		return nil, err
	}
	for _, w := range res.Warnings {
		if !slices.Contains(warnings, w) {
			warnings = append(warnings, w)
		}
	}
	if warnings == nil {
		warnings = []string{}
	}
	return warnings, nil
}

// RecordScreenState keeps the stored spec's state in step with what the
// user changed on the device, such as the open tab.
func RecordScreenState(ctx context.Context, device models.Device, display, path string, value any) error {
	screen, err := FindScreen(ctx, device.ID, display)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(path, "/") || strings.Count(path, "/") > 8 {
		return errors.New("state path must start with /")
	}
	unlock := lockScreen(screen.ID)
	defer unlock()
	screen, err = model.Query[models.DeviceScreen]().Find(ctx, screen.ID)
	if err != nil {
		return err
	}
	var spec map[string]any
	if json.Unmarshal(screen.Spec.V, &spec) != nil {
		return nil
	}
	state, _ := spec["state"].(map[string]any)
	if state == nil {
		state = map[string]any{}
		spec["state"] = state
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	cur := state
	for _, p := range parts[:len(parts)-1] {
		next, _ := cur[p].(map[string]any)
		if next == nil {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = value
	encoded, _ := json.Marshal(spec)
	if len(encoded) > uipreview.MaxSpecBytes {
		return fmt.Errorf("state would grow the spec past %d bytes", uipreview.MaxSpecBytes)
	}
	if err := model.Update(ctx, &screen, db.Values{"spec_json": db.NewJSON(json.RawMessage(encoded))}); err != nil {
		return err
	}
	broadcastScreen(ctx, device, screen)
	return nil
}

// UIEvent is one interaction on a device screen.
type UIEvent struct {
	ID       int64     `json:"id"`
	Display  string    `json:"display"`
	Element  string    `json:"element"`
	Event    string    `json:"event"`
	Value    any       `json:"value"`
	Region   string    `json:"region,omitempty"`
	Revision int       `json:"revision"`
	At       time.Time `json:"at"`
}

// RecordUIEvent publishes a device's ui.event as an atom/ui/event, which
// reaches event streams and agents waiting on the screen.
func RecordUIEvent(ctx context.Context, device models.Device, ev UIEvent) error {
	if ev.Display == "" {
		ev.Display = "main"
	}
	data, _ := json.Marshal(map[string]any{
		"display": ev.Display, "element": ev.Element, "event": ev.Event,
		"value": ev.Value, "region": ev.Region, "revision": ev.Revision,
	})
	if len(data) > MaxEventData {
		return fmt.Errorf("ui.event is longer than %d bytes", MaxEventData)
	}
	_, err := PublishEvent(ctx, PublishEventInput{
		TeamID:         device.TeamID,
		Name:           UIEventName,
		Data:           string(data),
		ContentType:    "application/json",
		SourceDeviceID: &device.ID,
		SourceName:     device.Name,
		Fleet:          device.Fleet,
		Private:        true,
	})
	return err
}

// ScreenEvents returns a screen's interactions after the event id `after`,
// waiting up to wait for one when there are none yet. A negative after means
// only interactions from now on.
func ScreenEvents(ctx context.Context, device models.Device, display string, after int64, wait time.Duration) ([]UIEvent, int64, error) {
	bus := services.From(ctx).Bus
	sub := bus.Register(device.TeamID, "", nil, "")
	defer bus.Unregister(sub)
	bus.Subscribe(sub, UIEventName, "")

	if after < 0 {
		latest, err := model.Query[models.DeviceEvent]().
			WhereEq("source_device_id", device.ID).WhereEq("name", UIEventName).
			OrderByDesc("id").First(ctx)
		after = 0
		if err == nil {
			after = latest.ID
		}
	}

	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		events, cursor, err := uiEventsAfter(ctx, device.ID, display, after)
		if err != nil || len(events) > 0 || wait <= 0 {
			return events, cursor, err
		}
		after = cursor
		select {
		case <-ctx.Done():
			return []UIEvent{}, after, nil
		case <-deadline.C:
			return []UIEvent{}, after, nil
		case <-sub.Events:
		}
	}
}

func uiEventsAfter(ctx context.Context, deviceID int64, display string, after int64) ([]UIEvent, int64, error) {
	rows, err := model.Query[models.DeviceEvent]().
		WhereEq("source_device_id", deviceID).WhereEq("name", UIEventName).
		Where("id", ">", after).OrderBy("id").Limit(50).Get(ctx)
	if err != nil {
		return nil, after, err
	}
	events := []UIEvent{}
	for _, row := range rows {
		after = row.ID
		var ev UIEvent
		if json.Unmarshal([]byte(row.Data), &ev) != nil || (display != "" && ev.Display != display) {
			continue
		}
		ev.ID = row.ID
		ev.At = row.PublishedAt
		events = append(events, ev)
	}
	return events, after, nil
}

// ViewFrame answers a device's ui.view.get with the team's view of that name.
func ViewFrame(ctx context.Context, device models.Device, display, name string) map[string]any {
	frame := map[string]any{"type": "ui.view", "display": display, "name": name}
	view, err := model.Query[models.UIView]().WhereEq("team_id", device.TeamID).WhereEq("name", name).First(ctx)
	if err != nil {
		frame["spec"] = map[string]any{
			"root": "missing",
			"elements": map[string]any{"missing": map[string]any{
				"type": "text", "props": map[string]any{"text": "No UI view named " + name, "size": "sm", "color": "muted"},
			}},
		}
		return frame
	}
	frame["spec"] = view.Spec.V
	return frame
}

// MaxScreenImageBytes is the most image data a device takes for one element.
const MaxScreenImageBytes = 64 << 10

const assetChunk = 6 << 10

// AssetRequest is a device's ui.asset.get: an asset drawn at width x height.
type AssetRequest struct {
	Display    string
	Name       string
	Width      int
	Height     int
	Format     string // rgb565 or mono
	Fit        string // contain or cover
	Background string // #rrggbb behind transparent or letterboxed parts
}

// AssetFrames converts a team asset for a device's panel and splits it into
// ui.asset frames the device reassembles.
func AssetFrames(ctx context.Context, device models.Device, req AssetRequest) []map[string]any {
	base := map[string]any{"type": "ui.asset", "display": req.Display, "name": req.Name, "width": req.Width, "height": req.Height, "format": req.Format}
	fail := func(msg string) []map[string]any {
		base["error"] = msg
		return []map[string]any{base}
	}
	if req.Width <= 0 || req.Height <= 0 || req.Width > 1024 || req.Height > 1024 {
		return fail("bad size")
	}
	asset, err := model.Query[models.UIAsset]().WhereEq("team_id", device.TeamID).WhereEq("name", req.Name).First(ctx)
	if err != nil {
		return fail("no asset named " + req.Name)
	}
	data, err := ConvertImage(asset.Data, req)
	if err != nil {
		return fail(err.Error())
	}
	if len(data) > MaxScreenImageBytes {
		return fail("image is too large for the device; make the element smaller")
	}
	frames := []map[string]any{}
	for off := 0; off < len(data); off += assetChunk {
		end := min(off+assetChunk, len(data))
		f := map[string]any{}
		for k, v := range base {
			f[k] = v
		}
		f["offset"] = off
		f["total"] = len(data)
		f["data"] = base64.StdEncoding.EncodeToString(data[off:end])
		frames = append(frames, f)
	}
	return frames
}

// MaxAssetPixels bounds an uploaded image, since decoding it takes 4 bytes a pixel.
const MaxAssetPixels = 4096 * 4096

// ConvertImage decodes a PNG, JPEG or GIF and draws it at the requested size:
// RGB565 little-endian, or 1 bit a pixel (set is white) dithered for
// monochrome panels.
func ConvertImage(src []byte, req AssetRequest) ([]byte, error) {
	// A small file can declare a huge image, so check its size before decoding it.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(src))
	if err != nil {
		return nil, errors.New("asset is not a PNG, JPEG or GIF")
	}
	if cfg.Width*cfg.Height > MaxAssetPixels {
		return nil, fmt.Errorf("asset is %dx%d; at most %d pixels in all", cfg.Width, cfg.Height, MaxAssetPixels)
	}
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, errors.New("asset is not a PNG, JPEG or GIF")
	}
	bg := parseHex(req.Background)
	canvas := image.NewRGBA(image.Rect(0, 0, req.Width, req.Height))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	b := img.Bounds()
	scaleW := float64(req.Width) / float64(b.Dx())
	scaleH := float64(req.Height) / float64(b.Dy())
	scale := min(scaleW, scaleH)
	if req.Fit == "cover" {
		scale = max(scaleW, scaleH)
	}
	w := int(float64(b.Dx())*scale + 0.5)
	h := int(float64(b.Dy())*scale + 0.5)
	dst := image.Rect((req.Width-w)/2, (req.Height-h)/2, (req.Width-w)/2+w, (req.Height-h)/2+h)
	draw.CatmullRom.Scale(canvas, dst, img, b, draw.Over, nil)

	if req.Format == "mono" {
		return ditherMono(canvas), nil
	}
	out := make([]byte, 0, req.Width*req.Height*2)
	for i := 0; i < len(canvas.Pix); i += 4 {
		r, g, bl := uint16(canvas.Pix[i]), uint16(canvas.Pix[i+1]), uint16(canvas.Pix[i+2])
		v := (r>>3)<<11 | (g>>2)<<5 | bl>>3
		out = append(out, byte(v), byte(v>>8))
	}
	return out, nil
}

// ditherMono turns an image into 1-bit rows with Floyd-Steinberg dithering,
// so photos keep their shading on an OLED.
func ditherMono(img *image.RGBA) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	lum := make([]float64, w*h)
	for i := range lum {
		p := img.Pix[i*4:]
		lum[i] = 0.299*float64(p[0]) + 0.587*float64(p[1]) + 0.114*float64(p[2])
	}
	rowBytes := (w + 7) / 8
	out := make([]byte, rowBytes*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			old := lum[y*w+x]
			on := old >= 128
			if on {
				out[y*rowBytes+x/8] |= 0x80 >> (x % 8)
			}
			e := old
			if on {
				e = old - 255
			}
			spread := func(dx, dy int, f float64) {
				if x+dx >= 0 && x+dx < w && y+dy < h {
					lum[(y+dy)*w+x+dx] += e * f
				}
			}
			spread(1, 0, 7.0/16)
			spread(-1, 1, 3.0/16)
			spread(0, 1, 5.0/16)
			spread(1, 1, 1.0/16)
		}
	}
	return out
}

func parseHex(s string) color.RGBA {
	var r, g, b uint8
	if _, err := fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return color.RGBA{A: 255}
	}
	return color.RGBA{R: r, G: g, B: b, A: 255}
}

func broadcastScreen(ctx context.Context, device models.Device, screen models.DeviceScreen) {
	services.From(ctx).Bus.BroadcastDeviceUpdate(eventbus.DeviceUpdate{
		Fleet:    device.Fleet,
		TeamID:   device.TeamID,
		DeviceID: device.ID,
		Screen:   &screen,
	})
}

// PushView sends a changed view to the online devices whose screens have a
// slot that loads it.
func PushView(ctx context.Context, teamID int64, name string) {
	screens, err := model.Query[models.DeviceScreen]().WhereEq("team_id", teamID).Get(ctx)
	if err != nil {
		return
	}
	bus := services.From(ctx).Bus
	for _, s := range screens {
		if !usesView(s.Spec.V, name) || !bus.IsDeviceOnline(s.DeviceID) {
			continue
		}
		device := models.Device{ID: s.DeviceID, TeamID: teamID}
		bus.SendToDevice(s.DeviceID, ViewFrame(ctx, device, s.Display, name))
	}
}

func usesView(spec json.RawMessage, name string) bool {
	var parsed struct {
		Elements map[string]struct {
			Type  string         `json:"type"`
			Props map[string]any `json:"props"`
		} `json:"elements"`
	}
	if json.Unmarshal(spec, &parsed) != nil {
		return false
	}
	for _, el := range parsed.Elements {
		if el.Type == "slot" && el.Props["name"] == name {
			return true
		}
	}
	return false
}
