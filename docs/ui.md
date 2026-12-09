# Device screens

An Atom device with a display shows a **spec**: a JSON description of its screen, drawn on the device by the SDK's renderer (`firmware/sdk/src/AtomUI*`). The firmware ships a spec of its own; Atom and agents replace or patch it over the device's WebSocket, and the screen redraws within a frame. The same renderer, compiled to WebAssembly (`uipreview/atom-ui.wasm`), draws previews on the server and in the console, so a preview matches the panel pixel for pixel.

[`uipreview/guide.md`](../uipreview/guide.md) is how to design a spec: elements, values, actions, sizes for each kind of panel, and generative regions. Agents read it through the `get_ui_catalog` MCP tool. This page covers the rest: the firmware API, display adapters, frames and endpoints.

## Firmware

```cpp
#include <Atom.h>
#include <AtomUICYD.h>

Atom device;
CydDisplay display;          // 320x240 ILI9341 with XPT2046 touch
Screen screen(display);      // "main"; pass a second argument to name another display

void setup() {
  screen.load(kSpec);        // the firmware's own spec, shown offline and restored by a reset
  device.add(screen);        // routes ui.* frames, sends ui.hello, runs the screen in device.loop()
  device.begin();
}
```

`firmware/examples/esp32-cyd-screen` is a complete sketch: tabs, a lamp on the CYD's RGB LED, a light sensor, and a generative region an agent fills.

A `$bind` or `$state` path with one segment, such as `/lamp`, reads the device's variable or `State` of that name when the spec's `state` has no such key, and controls bound to it write it on the device. So a toggle bound to a `Light` component works with no code and without a connection. Other useful calls:

| Call | What it does |
| --- | --- |
| `screen.set("/tab", "agent")`, `screen.get(path)` | Read and write the spec's state. Changes go to Atom as `ui.state`. |
| `screen.onAction("name", fn)` | Runs `fn` for `{"action": "name"}` in the spec. |
| `screen.onEvent(fn)` | Sees every press and change. |
| `screen.key(Key::Next)` | Moves focus for panels driven by buttons or an encoder (`Next`, `Previous`, `Select`, `Back`). |
| `screen.touch(x, y, down, millis())` | Feeds touches from a controller the adapter does not read. |

The renderer only links into firmware that adds a `Screen`; a sketch without one grows by under 2 KB. The CYD example uses 1.66 MB of flash, of which the fonts and icons are about 180 KB.

## Displays

A `Display` reports its size, depth (16 for RGB565, 1 for monochrome), and whether it has touch or keys, and takes rectangles of pixels. The renderer draws in strips of about 8 KB, so it needs no framebuffer, and repaints only the elements whose content changed.

| Panel | Adapter |
| --- | --- |
| Cheap Yellow Display (ESP32-2432S028R) | `AtomUICYD.h`: `CydDisplay`, touch calibrated for most boards (`display.raw()` reads raw values to recalibrate) |
| Any TFT that TFT_eSPI drives (ILI9341, ST7789, ST7735, ILI9488) | `AtomUITFT.h`: `TftDisplay(tft, rotation, touchReader)` |
| SSD1306 and SH1106 OLEDs, NeoMatrix and Protomatter LED matrices, GxEPD2 e-paper, other Adafruit GFX panels | `AtomUIGFX.h`: `GfxDisplay<Panel>(panel, info, flush)` |
| Anything else | `PixelDisplay(info, setPixel, flush)` |

Displays 64 pixels tall or smaller, and monochrome ones, get pixel fonts and no anti-aliasing; color displays get Geist with anti-aliased shapes.

## Frames

Each frame carries `display`, the screen's id. See [protocol.md](protocol.md) for the rest of the protocol.

| From | `type` | Fields | Meaning |
| --- | --- | --- | --- |
| Device | `ui.hello` | `display{id, width, height, depth, touch, keys, kind}`, `spec`, `revision` | Sent after `device.hello` for each screen. Atom answers with `ui.render` when it holds a pinned spec, and otherwise records the device's. |
| Atom | `ui.render` | `spec`, `revision`, `request_id` | Replace the spec. |
| Atom | `ui.patch` | `ops` (RFC 6902), `revision`, `request_id` | Apply ops to the spec, all or none. The device refuses a patch whose `revision` is not one more than its own, and Atom then sends `ui.render`. |
| Atom | `ui.reset` | `revision`, `request_id` | Show the firmware's own spec again. |
| Device | `ui.ack` | `request_id`, `revision`, `error` | Answer to the three above. |
| Device | `ui.event` | `element`, `event`, `value`, `region`, `revision` | A press or change inside a generative region, for agents. Stored as the event `atom/ui/event`. |
| Device | `ui.state` | `path`, `value` | The spec's state changed on the device. |
| Device | `ui.view.get` | `name` | A `slot` element wants a team UI view. Atom answers `ui.view` with `name` and `spec`. |
| Device | `ui.asset.get` | `name`, `width`, `height`, `format` (`rgb565` or `mono`), `fit` | An `image` element wants a team asset at its size. Atom answers with `ui.asset` chunks: `offset`, `total` and base64 `data` of at most 6 KB, or `error`. |

## API and MCP tools

All under `/api/v1`, with the `Operate` ability.

| Endpoint | MCP tool | Use |
| --- | --- | --- |
| `GET /ui/catalog` | `get_ui_catalog` | Element reference, icons, colors and the design guide; with a device, its displays. |
| `GET /devices/{device}/screens[/{display}]` | `get_device_screen` | Current spec, revision, panel and pin. |
| `PUT /devices/{device}/screens/{display}` with `spec` or `ops`, `revision`, `pin` | `set_device_screen`, `patch_device_screen` | Change the screen. Returns layout warnings and whether the device applied it within 5 seconds. An unpinned change to an offline device is refused (409); a pinned one is sent when it reconnects. |
| `DELETE /devices/{device}/screens/{display}` | `reset_device_screen` | Back to the firmware's spec. |
| `GET /devices/{device}/screens/{display}/preview` | `preview_device_screen` | PNG of the screen now, with live variable values. |
| `POST /ui/previews` | `preview_ui` | PNG of any spec on any display, after optional taps, with element boxes and warnings. |
| `GET /devices/{device}/screens/{display}/events` | `wait_for_screen_events` | Long-polls for `ui.event`s. |
| `PUT /ui/views/{view}` | `set_ui_view` | A named spec firmware loads into `slot` elements. |
| `POST /ui/assets` | `upload_ui_asset` | An image (up to 4 MB) that `image` elements show, converted for each panel. |

The console's device page has a Screen tab with a live preview you can tap, and a spec editor that shows warnings as you type.

## Building

- `uv run firmware/sdk/tools/gen_ui_assets.py` regenerates `AtomUIAssets.cpp` (fonts and icons) and `uipreview/icons_gen.go`.
- `firmware/sdk/tools/build_preview.sh` rebuilds `uipreview/atom-ui.wasm` with Zig; rerun it after changing `AtomUI*.cpp` so previews match the firmware.
- Host tests: `test/test_ui.cpp` in the SDK README's list, and `go test ./uipreview ./tests/feature -run Screen`.
