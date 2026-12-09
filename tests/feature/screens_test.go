package feature_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"app/models"
)

const lampSpec = `{
  "root": "app",
  "state": {"tab": "home"},
  "elements": {
    "app": {"type": "column", "props": {"padding": 10, "gap": 8}, "children": ["title", "lamp", "agent"]},
    "title": {"type": "text", "props": {"text": "Desk", "size": "lg"}},
    "lamp": {"type": "toggle", "props": {"label": "Lamp", "value": {"$bind": "/lamp"}}},
    "agent": {"type": "generative", "props": {"placeholder": "Ask me", "grow": 1}}
  }
}`

type screenRig struct {
	t      *testing.T
	app    context.Context
	ctx    context.Context
	url    string
	token  string
	device int64
	dev    string // the device token
}

func newScreenRig(t *testing.T) *screenRig {
	t.Helper()
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())
	team, _ := newTeam(t, appCtx)
	rig := &screenRig{t: t, app: appCtx, url: srv.URL, token: newToken(t, appCtx, team, models.TokenScopeAdmin)}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	rig.ctx = ctx

	var created deviceCreateResp
	rig.call(http.MethodPost, "/devices", map[string]any{"name": "cyd", "platform": "esp32"}, &created)
	rig.device, rig.dev = created.Device.ID, created.Token
	return rig
}

func (r *screenRig) call(method, path string, body any, out any) int {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, _ := json.Marshal(body)
		reader = bytes.NewReader(encoded)
	}
	req, _ := http.NewRequestWithContext(r.ctx, method, r.url+"/api/v1"+path, reader)
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			r.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
		}
	}
	return res.StatusCode
}

// connect dials as the device and reports its screen, as the SDK does after device.hello.
func (r *screenRig) connect(spec string, revision int) *websocket.Conn {
	r.t.Helper()
	wsURL := "ws" + strings.TrimPrefix(r.url, "http") + "/api/v1/ws?token=" + r.dev
	conn, _, err := websocket.Dial(r.ctx, wsURL, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { conn.CloseNow() })
	readFrameOfType(r.t, r.ctx, conn, "connected")
	if err := wsjson.Write(r.ctx, conn, map[string]any{
		"type":     "ui.hello",
		"display":  map[string]any{"id": "main", "width": 320, "height": 240, "depth": 16, "touch": true, "kind": "tft"},
		"revision": revision,
		"spec":     json.RawMessage(spec),
	}); err != nil {
		r.t.Fatal(err)
	}
	r.waitForScreen(func(s map[string]any) bool { return s["device_revision"] == float64(revision) })
	return conn
}

func (r *screenRig) waitForScreen(ok func(map[string]any) bool) map[string]any {
	r.t.Helper()
	for range 100 {
		var body struct {
			Screen map[string]any `json:"screen"`
		}
		if r.call(http.MethodGet, fmt.Sprintf("/devices/%d/screens/main", r.device), nil, &body) == http.StatusOK && ok(body.Screen) {
			return body.Screen
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.t.Fatal("the screen never reached the expected state")
	return nil
}

// answer acknowledges the next ui.* frame of kind as the SDK does, with err as the device's error.
func answer(t *testing.T, ctx context.Context, conn *websocket.Conn, kind, err string) wsFrame {
	t.Helper()
	frame := readFrameOfType(t, ctx, conn, kind)
	ack := map[string]any{"type": "ui.ack", "display": "main", "request_id": frame["request_id"], "revision": frame["revision"]}
	if err != "" {
		ack["error"] = err
	}
	if e := wsjson.Write(ctx, conn, ack); e != nil {
		t.Fatal(e)
	}
	return frame
}

func TestScreensPatchReachesTheDeviceAndFallsBackToAFullRender(t *testing.T) {
	rig := newScreenRig(t)
	conn := rig.connect(lampSpec, 0)

	type result struct {
		Screen      models.DeviceScreen `json:"screen"`
		Warnings    []string            `json:"warnings"`
		Delivered   bool                `json:"delivered"`
		DeviceError string              `json:"device_error"`
	}
	done := make(chan result, 1)
	ops := []map[string]any{
		{"op": "add", "path": "/elements/agent.q", "value": map[string]any{"type": "button", "props": map[string]any{"label": "Turn it off?"}}},
		{"op": "add", "path": "/elements/agent/children", "value": []string{"agent.q"}},
	}
	go func() {
		var res result
		rig.call(http.MethodPatch, fmt.Sprintf("/devices/%d/screens/main", rig.device), map[string]any{"ops": ops}, &res)
		done <- res
	}()
	patch := answer(t, rig.ctx, conn, "ui.patch", "")
	if patch["revision"] != float64(1) || len(patch["ops"].([]any)) != 2 {
		t.Fatalf("expected the ops as revision 1, got %+v", patch)
	}
	res := <-done
	if !res.Delivered || res.Screen.Revision != 1 || res.Screen.DeviceRevision != 1 {
		t.Fatalf("expected revision 1 applied on the device, got %+v", res)
	}
	var spec map[string]any
	_ = json.Unmarshal(res.Screen.Spec.V, &spec)
	if spec["elements"].(map[string]any)["agent.q"] == nil {
		t.Fatalf("the stored spec lacks the patched element: %s", res.Screen.Spec.V)
	}

	// A device that refuses the patch (it missed a revision) gets the whole spec.
	go func() {
		var res result
		rig.call(http.MethodPatch, fmt.Sprintf("/devices/%d/screens/main", rig.device), map[string]any{
			"ops": []map[string]any{{"op": "replace", "path": "/elements/title/props/text", "value": "Office"}},
		}, &res)
		done <- res
	}()
	answer(t, rig.ctx, conn, "ui.patch", "stale revision: the device is at 0")
	render := answer(t, rig.ctx, conn, "ui.render", "")
	title := render["spec"].(map[string]any)["elements"].(map[string]any)["title"].(map[string]any)["props"].(map[string]any)["text"]
	if render["revision"] != float64(2) || title != "Office" {
		t.Fatalf("expected the full spec at revision 2, got %+v", render)
	}
	if res := <-done; !res.Delivered || res.Screen.DeviceRevision != 2 {
		t.Fatalf("expected the render to count as delivered, got %+v", res)
	}

	// An optimistic revision that is out of date is refused before anything is sent.
	status := rig.call(http.MethodPatch, fmt.Sprintf("/devices/%d/screens/main", rig.device), map[string]any{
		"revision": 1, "ops": []map[string]any{{"op": "remove", "path": "/elements/title"}},
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("expected 409 for a stale revision, got %d", status)
	}
}

func TestScreensRefuseBrokenSpecsWithReasons(t *testing.T) {
	rig := newScreenRig(t)
	rig.connect(lampSpec, 0)

	var body struct {
		Errors map[string][]string `json:"errors"`
	}
	status := rig.call(http.MethodPut, fmt.Sprintf("/devices/%d/screens/main", rig.device), map[string]any{
		"spec": map[string]any{"root": "app", "elements": map[string]any{
			"app":  map[string]any{"type": "colum", "children": []string{"gone"}},
			"lone": map[string]any{"type": "text", "props": map[string]any{"text": map[string]any{"$state": "temp"}}},
		}},
	}, &body)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", status)
	}
	joined := strings.Join(body.Errors["spec"], "\n")
	for _, want := range []string{`app: unknown type "colum"`, `lone.props.text: $state must be a path`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q among the problems, got:\n%s", want, joined)
		}
	}

	// Removing an element a parent still names breaks the tree, so the patch is refused.
	status = rig.call(http.MethodPatch, fmt.Sprintf("/devices/%d/screens/main", rig.device), map[string]any{
		"ops": []map[string]any{{"op": "remove", "path": "/elements/lamp"}},
	}, &body)
	if status != http.StatusUnprocessableEntity || !strings.Contains(strings.Join(body.Errors["spec"], " "), `child "lamp" is not an element`) {
		t.Fatalf("expected the dangling child to be refused, got %d %+v", status, body)
	}
}

func TestPinnedScreensSurviveRebootsAndUnpinnedNeedTheDevice(t *testing.T) {
	rig := newScreenRig(t)
	conn := rig.connect(lampSpec, 0)
	conn.Close(websocket.StatusNormalClosure, "")
	rig.waitForScreen(func(map[string]any) bool {
		var d deviceResp
		rig.call(http.MethodGet, fmt.Sprintf("/devices/%d", rig.device), nil, &d)
		return !d.Device.Online
	})

	path := fmt.Sprintf("/devices/%d/screens/main", rig.device)
	pinned := `{"root":"t","elements":{"t":{"type":"text","props":{"text":"From Atom"}}}}`
	if status := rig.call(http.MethodPut, path, map[string]any{"spec": json.RawMessage(pinned)}, nil); status != http.StatusConflict {
		t.Fatalf("expected 409 for an unpinned change to an offline device, got %d", status)
	}
	var res struct {
		Delivered bool `json:"delivered"`
	}
	if status := rig.call(http.MethodPut, path, map[string]any{"spec": json.RawMessage(pinned), "pin": true}, &res); status != http.StatusOK || res.Delivered {
		t.Fatalf("expected a stored, undelivered pinned spec, got %d %+v", status, res)
	}

	// The device reboots into its firmware's spec; Atom sends the pinned one back.
	wsURL := "ws" + strings.TrimPrefix(rig.url, "http") + "/api/v1/ws?token=" + rig.dev
	conn, _, err := websocket.Dial(rig.ctx, wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readFrameOfType(t, rig.ctx, conn, "connected")
	_ = wsjson.Write(rig.ctx, conn, map[string]any{"type": "ui.hello", "display": map[string]any{"id": "main", "width": 320, "height": 240, "depth": 16}, "revision": 0, "spec": json.RawMessage(lampSpec)})
	render := readFrameOfType(t, rig.ctx, conn, "ui.render")
	if render["revision"] != float64(1) || !strings.Contains(fmt.Sprint(render["spec"]), "From Atom") {
		t.Fatalf("expected the pinned spec at revision 1, got %+v", render)
	}

	// Resetting unpins it and has the device show its own spec again.
	done := make(chan int, 1)
	go func() { done <- rig.call(http.MethodDelete, path, nil, nil) }()
	answer(t, rig.ctx, conn, "ui.reset", "")
	if status := <-done; status != http.StatusOK {
		t.Fatalf("reset: %d", status)
	}
	screen := rig.waitForScreen(func(s map[string]any) bool { return s["pinned"] == false })
	if !strings.Contains(fmt.Sprint(screen["spec"]), "Desk") {
		t.Fatalf("expected the firmware's spec back after a reset, got %v", screen["spec"])
	}
}

func TestAgentsHearInteractionsInGenerativeRegions(t *testing.T) {
	rig := newScreenRig(t)
	conn := rig.connect(lampSpec, 0)
	path := fmt.Sprintf("/devices/%d/screens/main/events", rig.device)

	type eventsResp struct {
		Events []struct {
			ID      int64  `json:"id"`
			Element string `json:"element"`
			Event   string `json:"event"`
			Value   any    `json:"value"`
			Region  string `json:"region"`
		} `json:"events"`
		Cursor int64 `json:"cursor"`
	}
	waiting := make(chan eventsResp, 1)
	go func() {
		var body eventsResp
		rig.call(http.MethodGet, path+"?wait=10", nil, &body)
		waiting <- body
	}()
	time.Sleep(200 * time.Millisecond) // the waiter subscribes before the tap
	_ = wsjson.Write(rig.ctx, conn, map[string]any{"type": "ui.event", "display": "main", "element": "agent.yes", "event": "press", "region": "agent", "revision": 3})

	select {
	case got := <-waiting:
		if len(got.Events) != 1 || got.Events[0].Element != "agent.yes" || got.Events[0].Region != "agent" || got.Cursor != got.Events[0].ID {
			t.Fatalf("expected the press, got %+v", got)
		}
		// Events after the cursor come back without waiting once they exist.
		_ = wsjson.Write(rig.ctx, conn, map[string]any{"type": "ui.event", "display": "main", "element": "agent.level", "event": "change", "value": 40, "region": "agent"})
		var next eventsResp
		for range 50 {
			rig.call(http.MethodGet, fmt.Sprintf("%s?after=%d", path, got.Cursor), nil, &next)
			if len(next.Events) > 0 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if len(next.Events) != 1 || next.Events[0].Value != float64(40) {
			t.Fatalf("expected the change after the cursor, got %+v", next)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the waiting agent never heard the press")
	}

	// A tab the user picked on the device is in the stored spec's state.
	_ = wsjson.Write(rig.ctx, conn, map[string]any{"type": "ui.state", "display": "main", "path": "/tab", "value": "agent"})
	rig.waitForScreen(func(s map[string]any) bool {
		return s["spec"].(map[string]any)["state"].(map[string]any)["tab"] == "agent"
	})
}

func TestScreenPreviewsDrawWithTheFirmwareRenderer(t *testing.T) {
	rig := newScreenRig(t)
	rig.connect(lampSpec, 0)

	var preview struct {
		Image struct {
			Data string `json:"data"`
		} `json:"image"`
		Scale    int               `json:"scale"`
		Boxes    map[string][4]int `json:"boxes"`
		Warnings []string          `json:"warnings"`
	}
	if status := rig.call(http.MethodGet, fmt.Sprintf("/devices/%d/screens/main/preview?scale=1", rig.device), nil, &preview); status != http.StatusOK {
		t.Fatalf("preview: %d", status)
	}
	raw, _ := base64.StdEncoding.DecodeString(preview.Image.Data)
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil || img.Bounds().Dx() != 320 || img.Bounds().Dy() != 240 {
		t.Fatalf("expected a 320x240 PNG, got %v %v", img, err)
	}
	if preview.Boxes["lamp"][1] <= preview.Boxes["title"][1] || len(preview.Warnings) != 0 {
		t.Fatalf("expected the lamp under the title and no warnings, got %+v", preview)
	}

	// A draft on a 128x64 OLED: tapping the toggle writes the lamp variable, and text
	// that cannot fit comes back as a warning.
	var draft struct {
		Warnings []string         `json:"warnings"`
		Sent     []map[string]any `json:"sent"`
	}
	rig.call(http.MethodPost, "/ui/previews", map[string]any{
		"display": map[string]any{"width": 128, "height": 64, "depth": 1, "keys": true},
		"values":  map[string]any{"lamp": false},
		"spec": map[string]any{"root": "c", "elements": map[string]any{
			"c":    map[string]any{"type": "column", "children": []string{"lamp", "long"}},
			"lamp": map[string]any{"type": "toggle", "props": map[string]any{"label": "Lamp", "value": map[string]any{"$bind": "/lamp"}}},
			"long": map[string]any{"type": "text", "props": map[string]any{"text": strings.Repeat("far too much text ", 20), "lines": 2}},
		}},
		"taps": [][2]int{{100, 6}},
	}, &draft)
	if len(draft.Sent) != 1 || draft.Sent[0]["type"] != "variable.write" || draft.Sent[0]["value"] != true {
		t.Fatalf("expected the tap to write lamp=true, got %+v", draft.Sent)
	}
	if !strings.Contains(strings.Join(draft.Warnings, "\n"), "long: text does not fit") {
		t.Fatalf("expected a cut-off warning, got %v", draft.Warnings)
	}
}

func TestDevicesGetAssetsConvertedForTheirPanel(t *testing.T) {
	rig := newScreenRig(t)
	conn := rig.connect(lampSpec, 0)

	// A 40x20 image, left half white and right half black.
	src := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			if x < 20 {
				src.Set(x, y, color.White)
			} else {
				src.Set(x, y, color.Black)
			}
		}
	}
	var encoded bytes.Buffer
	_ = png.Encode(&encoded, src)
	var form bytes.Buffer
	mp := multipart.NewWriter(&form)
	_ = mp.WriteField("name", "logo")
	part, _ := mp.CreateFormFile("file", "logo.png")
	_, _ = part.Write(encoded.Bytes())
	_ = mp.Close()
	req, _ := http.NewRequestWithContext(rig.ctx, http.MethodPost, rig.url+"/api/v1/ui/assets", &form)
	req.Header.Set("Authorization", "Bearer "+rig.token)
	req.Header.Set("Content-Type", mp.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %v %v", err, res)
	}
	res.Body.Close()

	_ = wsjson.Write(rig.ctx, conn, map[string]any{"type": "ui.asset.get", "display": "main", "name": "logo", "width": 16, "height": 8, "format": "rgb565", "background": "#000000"})
	frame := readFrameOfType(t, rig.ctx, conn, "ui.asset")
	data, _ := base64.StdEncoding.DecodeString(frame["data"].(string))
	if frame["total"] != float64(16*8*2) || len(data) != 16*8*2 {
		t.Fatalf("expected 256 bytes of RGB565, got %+v", frame)
	}
	pixel := func(x, y int) uint16 { return uint16(data[(y*16+x)*2]) | uint16(data[(y*16+x)*2+1])<<8 }
	if pixel(2, 4) != 0xffff || pixel(13, 4) != 0x0000 {
		t.Fatalf("expected white on the left and black on the right, got %04x %04x", pixel(2, 4), pixel(13, 4))
	}

	_ = wsjson.Write(rig.ctx, conn, map[string]any{"type": "ui.asset.get", "display": "main", "name": "nope", "width": 16, "height": 8, "format": "mono"})
	if missing := readFrameOfType(t, rig.ctx, conn, "ui.asset"); missing["error"] != "no asset named nope" {
		t.Fatalf("expected a missing-asset error, got %+v", missing)
	}
}

func TestScreensBelongToTheirTeam(t *testing.T) {
	rig := newScreenRig(t)
	rig.connect(lampSpec, 0)

	team, _ := newTeam(t, rig.app)
	other := *rig
	other.token = newToken(t, rig.app, team, models.TokenScopeAdmin)
	path := fmt.Sprintf("/devices/%d/screens/main", rig.device)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, path, nil},
		{http.MethodPut, path, map[string]any{"spec": json.RawMessage(lampSpec), "pin": true}},
		{http.MethodGet, path + "/events", nil},
		{http.MethodGet, path + "/preview", nil},
		{http.MethodPost, "/ui/previews", map[string]any{"device": rig.device, "spec": json.RawMessage(lampSpec)}},
	} {
		if status := other.call(c.method, c.path, c.body, nil); status != http.StatusNotFound {
			t.Fatalf("%s %s from another team: expected 404, got %d", c.method, c.path, status)
		}
	}

	// A token for another fleet of the same team can't see the screen, and can't add the
	// team-wide views and images that every fleet's devices load.
	var fleet struct {
		Fleet struct {
			ID int64 `json:"id"`
		} `json:"fleet"`
	}
	rig.call(http.MethodPost, "/fleets", map[string]any{"name": "lab"}, &fleet)
	var token struct {
		Plaintext string `json:"plaintext"`
	}
	rig.call(http.MethodPost, "/tokens", map[string]any{"name": "lab", "scope": "fleet", "fleet_id": fleet.Fleet.ID}, &token)
	lab := *rig
	lab.token = token.Plaintext
	if status := lab.call(http.MethodGet, path, nil, nil); status != http.StatusNotFound {
		t.Fatalf("screen from another fleet: expected 404, got %d", status)
	}
	if status := lab.call(http.MethodPut, "/ui/views/banner", map[string]any{"spec": json.RawMessage(lampSpec)}, nil); status != http.StatusForbidden {
		t.Fatalf("view from a fleet token: expected 403, got %d", status)
	}
	if status := lab.call(http.MethodPost, "/ui/assets", map[string]any{"name": "logo"}, nil); status != http.StatusForbidden {
		t.Fatalf("asset from a fleet token: expected 403, got %d", status)
	}
}
