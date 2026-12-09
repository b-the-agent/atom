// Package uipreview draws device screen specs with the firmware's own renderer, built for
// WebAssembly (firmware/sdk/tools/build_preview.sh writes atom-ui.wasm), so a preview has the
// same layout, fonts and pixels as the device.
package uipreview

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"golang.org/x/image/draw"
)

//go:embed atom-ui.wasm
var wasm []byte

// Display is the panel a spec is drawn for, as the device reports it in ui.hello.
type Display struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Depth  int    `json:"depth"`
	Touch  bool   `json:"touch"`
	Keys   bool   `json:"keys"`
	Kind   string `json:"kind"`
}

// Valid reports whether the display can be drawn: 1 to MaxDisplay pixels each way, 1 or 16 bits.
func (d Display) Valid() bool {
	return d.Width > 0 && d.Height > 0 && d.Width <= MaxDisplay && d.Height <= MaxDisplay && (d.Depth == 1 || d.Depth == 16)
}

// MaxDisplay is the widest and tallest panel Atom draws.
const MaxDisplay = 1024

// Result is a drawn spec: the frame, where each element landed, and what looks wrong.
type Result struct {
	Image    *image.RGBA       `json:"-"`
	Boxes    map[string][4]int `json:"boxes"`
	Warnings []string          `json:"warnings"`
	Sent     []map[string]any  `json:"sent,omitempty"`
	Revision int               `json:"revision"`
}

// ErrSpec is a spec the renderer refuses, such as one whose root is not an element.
var ErrSpec = errors.New("invalid spec")

type renderer struct {
	mod api.Module
}

var (
	once    sync.Once
	pool    chan *renderer
	initErr error
	runtime wazero.Runtime
	module  wazero.CompiledModule
)

const (
	instances = 2
	// A render's time and memory, so a hostile spec or long list of steps can't hold an instance.
	renderTimeout = 2 * time.Second
	memoryPages   = 512 // 32 MB
	// MaxSteps bounds the taps and frames a preview runs after loading.
	MaxSteps = 32
	// MaxValuesBytes bounds the device values a preview draws with.
	MaxValuesBytes = 64 << 10
)

func setup() {
	ctx := context.Background()
	runtime = wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithCloseOnContextDone(true).WithMemoryLimitPages(memoryPages))
	wasi_snapshot_preview1.MustInstantiate(ctx, runtime)
	module, initErr = runtime.CompileModule(ctx, wasm)
	if initErr != nil {
		return
	}
	pool = make(chan *renderer, instances)
	for range instances {
		r, err := newRenderer(ctx)
		if err != nil {
			initErr = err
			return
		}
		pool <- r
	}
}

func newRenderer(ctx context.Context) (*renderer, error) {
	mod, err := runtime.InstantiateModule(ctx, module, wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize"))
	if err != nil {
		return nil, err
	}
	return &renderer{mod: mod}, nil
}

func acquire(ctx context.Context) (*renderer, error) {
	once.Do(setup)
	if initErr != nil {
		return nil, initErr
	}
	select {
	case r := <-pool:
		return r, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// release returns r to the pool, or replaces it when a call failed: a timed-out instance is
// closed, and a trapped one may have a half-updated heap.
func release(r *renderer, ok bool) {
	if !ok {
		_ = r.mod.Close(context.Background())
		fresh, err := newRenderer(context.Background())
		if err != nil {
			// Keep the pool's size; the next render reports the closed module's error.
			pool <- r
			return
		}
		r = fresh
	}
	pool <- r
}

// Step is something that happens to the screen after it loads: a tap at X, Y, or a cloud frame
// such as ui.patch.
type Step struct {
	Tap   *[2]int        `json:"tap,omitempty"`
	Frame map[string]any `json:"frame,omitempty"`
}

// Render draws spec on display with the device variables in values, then runs steps.
func Render(ctx context.Context, spec json.RawMessage, display Display, values map[string]any, steps ...Step) (Result, error) {
	if !display.Valid() {
		return Result{}, fmt.Errorf("%w: display must be 1 to %d pixels each way with depth 1 or 16", ErrSpec, MaxDisplay)
	}
	if len(spec) > 4*MaxSpecBytes {
		return Result{}, fmt.Errorf("%w: spec is %d bytes", ErrSpec, len(spec))
	}
	if len(steps) > MaxSteps {
		return Result{}, fmt.Errorf("%w: at most %d steps", ErrSpec, MaxSteps)
	}
	if values == nil {
		values = map[string]any{}
	}
	encoded, _ := json.Marshal(values)
	if len(encoded) > MaxValuesBytes {
		return Result{}, fmt.Errorf("%w: values are %d bytes; at most %d", ErrSpec, len(encoded), MaxValuesBytes)
	}
	r, err := acquire(ctx)
	if err != nil {
		return Result{}, err
	}
	// The render outlives a cancelled request so the instance is never closed mid-call.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), renderTimeout)
	defer cancel()
	res, err := r.render(rctx, spec, display, encoded, steps)
	release(r, err == nil || errors.Is(err, ErrSpec))
	return res, err
}

func (r *renderer) render(ctx context.Context, spec json.RawMessage, display Display, encoded []byte, steps []Step) (Result, error) {

	opts, _ := json.Marshal(display)
	if code, err := r.callText(ctx, "atom_ui_create", opts); err != nil || code != 0 {
		return Result{}, fmt.Errorf("creating the preview screen: %v", err)
	}
	if code, err := r.callText(ctx, "atom_ui_load", spec); err != nil {
		return Result{}, err
	} else if code != 0 {
		msg, _ := r.callString(ctx, "atom_ui_error")
		return Result{}, fmt.Errorf("%w: %s", ErrSpec, msg)
	}
	if _, err := r.callText(ctx, "atom_ui_values", encoded); err != nil {
		return Result{}, err
	}
	now := uint64(0)
	frame := func() error {
		_, err := r.mod.ExportedFunction("atom_ui_frame").Call(ctx, now)
		now += 120
		return err
	}
	if err := frame(); err != nil {
		return Result{}, err
	}
	for _, step := range steps {
		switch {
		case step.Tap != nil:
			for _, down := range []uint64{1, 0} {
				if _, err := r.mod.ExportedFunction("atom_ui_touch").Call(ctx, uint64(step.Tap[0]), uint64(step.Tap[1]), down, now); err != nil {
					return Result{}, err
				}
				if err := frame(); err != nil {
					return Result{}, err
				}
			}
		case step.Frame != nil:
			encoded, _ := json.Marshal(step.Frame)
			if _, err := r.callText(ctx, "atom_ui_receive", encoded); err != nil {
				return Result{}, err
			}
			if err := frame(); err != nil {
				return Result{}, err
			}
		}
	}

	var res Result
	inspect, err := r.callString(ctx, "atom_ui_inspect")
	if err != nil {
		return Result{}, err
	}
	if err := json.Unmarshal([]byte(inspect), &res); err != nil {
		return Result{}, err
	}
	sent, err := r.callString(ctx, "atom_ui_sent")
	if err != nil {
		return Result{}, err
	}
	_ = json.Unmarshal([]byte(sent), &res.Sent)
	if res.Warnings == nil {
		res.Warnings = []string{}
	}

	ptr, err := r.mod.ExportedFunction("atom_ui_pixels").Call(ctx)
	if err != nil {
		return Result{}, err
	}
	raw, ok := r.mod.Memory().Read(uint32(ptr[0]), uint32(display.Width*display.Height*2))
	if !ok {
		return Result{}, errors.New("reading the preview's pixels")
	}
	img := image.NewRGBA(image.Rect(0, 0, display.Width, display.Height))
	for i := 0; i < display.Width*display.Height; i++ {
		v := uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
		img.Pix[4*i] = uint8((v >> 11 & 0x1f) * 255 / 31)
		img.Pix[4*i+1] = uint8((v >> 5 & 0x3f) * 255 / 63)
		img.Pix[4*i+2] = uint8((v & 0x1f) * 255 / 31)
		img.Pix[4*i+3] = 255
	}
	res.Image = img
	return res, nil
}

// PNG encodes a frame scaled up by scale with sharp pixels, so small panels stay legible.
// The result is at most 2048 pixels each way.
func PNG(img *image.RGBA, scale int) []byte {
	var src image.Image = img
	b := img.Bounds()
	scale = min(scale, 2048/max(b.Dx(), b.Dy(), 1))
	if scale > 1 {
		big := image.NewRGBA(image.Rect(0, 0, b.Dx()*scale, b.Dy()*scale))
		draw.NearestNeighbor.Scale(big, big.Bounds(), img, b, draw.Src, nil)
		src = big
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, src)
	return buf.Bytes()
}

// Scale picks a magnification that makes a panel at least 320 pixels wide, up to 8x.
func Scale(d Display) int {
	s := 1
	for d.Width*s < 320 && s < 8 {
		s++
	}
	return s
}

func (r *renderer) callText(ctx context.Context, name string, text []byte) (int32, error) {
	alloc := r.mod.ExportedFunction("atom_alloc")
	free := r.mod.ExportedFunction("atom_free")
	res, err := alloc.Call(ctx, uint64(len(text)))
	if err != nil {
		return 0, err
	}
	ptr := uint32(res[0])
	defer free.Call(ctx, uint64(ptr)) //nolint:errcheck
	if !r.mod.Memory().Write(ptr, text) {
		return 0, errors.New("writing to the preview's memory")
	}
	out, err := r.mod.ExportedFunction(name).Call(ctx, uint64(ptr), uint64(len(text)))
	if err != nil {
		return 0, err
	}
	if len(out) == 0 {
		return 0, nil
	}
	return int32(uint32(out[0])), nil
}

func (r *renderer) callString(ctx context.Context, name string) (string, error) {
	out, err := r.mod.ExportedFunction(name).Call(ctx)
	if err != nil {
		return "", err
	}
	return r.cString(uint32(out[0])), nil
}

func (r *renderer) cString(ptr uint32) string {
	mem := r.mod.Memory()
	var b []byte
	for {
		chunk, ok := mem.Read(ptr, 256)
		if !ok {
			chunk, _ = mem.Read(ptr, mem.Size()-ptr)
		}
		if i := bytes.IndexByte(chunk, 0); i >= 0 {
			return string(append(b, chunk[:i]...))
		}
		if len(chunk) == 0 {
			return string(b)
		}
		b = append(b, chunk...)
		ptr += uint32(len(chunk))
	}
}
