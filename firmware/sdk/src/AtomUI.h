// AtomUI.h — screens for Atom devices: a touchscreen like the CYD's, a small OLED, an LED matrix.
//
// A screen shows a spec: a flat map of elements, the same shape Atom's dashboards use, which the
// sketch can embed and Atom (or an agent) can replace or patch while the device runs:
//
//   {
//     "root": "home",
//     "state": {"page": "home"},
//     "elements": {
//       "home":  {"type": "column", "props": {"gap": 8, "padding": 12}, "children": ["title", "power"]},
//       "title": {"type": "text", "props": {"text": "Desk lamp", "size": "lg"}},
//       "power": {"type": "toggle", "props": {"label": "Power", "value": {"$bind": "/power"}}}
//     }
//   }
//
// `{"$state": "/power"}` reads the screen's own state, or else the device's variable or State of
// that name; `{"$bind": ...}` also writes it back when the user changes the control. Buttons run
// actions on the device itself (set a state, call a function, publish an event), so the screen
// works offline. A `generative` element is a region a connected agent fills while the user taps
// through it: every interaction inside it reaches Atom as a ui.event, and the agent answers with a
// patch. docs/ui.md lists every element and prop.
//
//   TftDisplay display(tft, touch);   // AtomUITFT.h; AtomUIGFX.h covers Adafruit GFX displays
//   Screen screen(display);
//   screen.load(R"json({...})json");
//   device.add(screen);               // after this the cloud can see and drive it
//
// Uses only std types and ArduinoJson so it runs in host tests and in Atom's browser preview.

#ifndef ATOM_UI_H
#define ATOM_UI_H

#include <cstdint>
#include <functional>
#include <map>
#include <string>
#include <vector>

#include "AtomJson.h"
#include "AtomProtocol.h"
#include "AtomUIAssets.h"

namespace atom {
namespace ui {

struct Rect {
  int16_t x = 0;
  int16_t y = 0;
  int16_t w = 0;
  int16_t h = 0;

  bool empty() const { return w <= 0 || h <= 0; }
  int16_t right() const { return x + w; }
  int16_t bottom() const { return y + h; }
  bool contains(int16_t px, int16_t py) const {
    return px >= x && py >= y && px < right() && py < bottom();
  }
  Rect intersect(const Rect& o) const;
  Rect unite(const Rect& o) const;
  bool operator==(const Rect& o) const { return x == o.x && y == o.y && w == o.w && h == o.h; }
  bool operator!=(const Rect& o) const { return !(*this == o); }
};

struct DisplayInfo {
  uint16_t width = 0;
  uint16_t height = 0;
  // 16: RGB565 color. 1: monochrome, which gets pixel fonts and no anti-aliasing.
  uint8_t depth = 16;
  bool touch = false;
  // Navigated with next / previous / select keys (buttons or an encoder) instead of touch.
  bool keys = false;
  // tft, oled, matrix, epaper or lcd: what agents should design for.
  const char* kind = "tft";
};

// A panel the screen draws on. write() gets finished RGB565 pixels in strips; a monochrome
// display decides on/off itself (Screen only draws black and white on one).
class Display {
 public:
  virtual ~Display() = default;
  virtual DisplayInfo info() const = 0;
  virtual void begin() {}
  // w * h pixels, row by row.
  virtual void write(int16_t x, int16_t y, uint16_t w, uint16_t h, const uint16_t* pixels) = 0;
  // After the strips of one frame: send a framebuffer (SSD1306) or latch a matrix.
  virtual void flush() {}
  // The touched point in screen pixels, or false.
  virtual bool readTouch(int16_t& x, int16_t& y) {
    (void)x;
    (void)y;
    return false;
  }
  // 0-255, for displays that can dim. The spec's theme.brightness sets it.
  virtual void brightness(uint8_t level) { (void)level; }
};

enum class Key : uint8_t { Next, Previous, Select, Back };

// What the user did: pressed a button, flipped a toggle, moved a slider.
struct UiEvent {
  std::string display;
  std::string element;
  std::string event;  // press, long_press, change, back
  DeviceValue value;
  std::string region;  // the generative element it happened in, if any
};

// What a screen needs from the device. AtomClient implements it; tests and the preview fake it.
class UiHost {
 public:
  virtual ~UiHost() = default;
  // A cloud variable or exposed State by name.
  virtual bool readValue(const std::string& name, DeviceValue& out) = 0;
  // Sets a writable State or a variable. False, with the reason in error, when it refuses.
  virtual bool writeValue(const std::string& name, const DeviceValue& value, std::string* error) = 0;
  // Runs one of the device's own functions, as the cloud would.
  virtual bool callFunction(const std::string& name, const std::string& arg, std::string* error) = 0;
  virtual bool publish(const std::string& name, const std::string& data) = 0;
  // Sends a ui.* frame to Atom. False while offline.
  virtual bool sendFrame(const std::string& json) = 0;
  virtual bool online() const = 0;
};

enum class Kind : uint8_t {
  Unknown, Column, Row, Stack, Grid, Pages, Text, Icon, Image, Stat, Progress, Gauge, Sparkline,
  Divider, Spacer, Badge, Button, Toggle, Slider, Stepper, Segmented, Generative, Slot,
};

// The element types this runtime draws, for the catalog and the server's checks.
const char* kindName(Kind kind);
Kind kindFromName(const char* name);

using Color = uint16_t;  // RGB565

struct Theme {
  Color bg, surface, raised, line, fg, muted, subtle, accent, accentFg, signal, warn, danger;
  bool pixel = false;  // pixel fonts, no anti-aliasing
  bool mono = false;
  uint8_t radius = 8;
  uint8_t pad = 12;
  uint8_t gap = 8;
  uint8_t control = 40;  // height of buttons and other controls
  uint8_t brightness = 255;
  FontId fonts[7];  // xs, sm, md, lg, xl, xxl, huge
};

class Surface;

class Screen {
 public:
  explicit Screen(Display& display, const char* id = "main");
  virtual ~Screen();
  Screen(const Screen&) = delete;
  Screen& operator=(const Screen&) = delete;

  // The sketch's own spec, shown until Atom sends another and restored by a reset. False, with
  // the reason in error, when it is not a valid spec.
  bool load(const char* json, std::string* error = nullptr);
  bool load(const std::string& json, std::string* error = nullptr) {
    return load(json.c_str(), error);
  }

  // AtomClient calls these through the vtable, so a sketch without a screen links none of the
  // renderer or its fonts.
  virtual void begin();
  virtual void loop(uint32_t nowMs);
  void attach(UiHost* host) { host_ = host; }

  // The screen's own state (spec.state), by JSON pointer such as "/page".
  bool set(const std::string& path, const DeviceValue& value);
  DeviceValue get(const std::string& path) const;

  // Drives the screen without touch: next and previous move the focus, select presses.
  void key(Key k);
  // Feeds a touch from somewhere other than Display::readTouch(), such as the browser preview.
  void touch(int16_t x, int16_t y, bool down, uint32_t nowMs);

  // Every interaction, before its actions run.
  void onEvent(std::function<void(const UiEvent&)> cb) { onEvent_ = std::move(cb); }
  // {"action": "<name>", ...} for a name the runtime does not know runs this.
  void onAction(const std::string& name, std::function<void(const UiEvent&)> cb) {
    actions_[name] = std::move(cb);
  }

  const std::string& id() const { return id_; }
  uint32_t revision() const { return revision_; }
  DisplayInfo info() const { return display_.info(); }
  // The current spec as JSON.
  std::string spec() const;
  const std::string& lastError() const { return error_; }
  // Redraws everything on the next loop().
  void invalidate() { fullRepaint_ = true; }

  // ---- Atom (called by AtomClient) ----
  virtual std::string helloFrame() const;
  // Handles a ui.* frame addressed to this display. False when it is for another display.
  virtual bool handleFrame(JsonObjectConst frame);
  virtual void connected();

  // ---- For the preview and tests ----
  // Rebuilds and lays the spec out now; elementBox() then reports where an element landed.
  void layoutNow(uint32_t nowMs);
  bool elementBox(const std::string& key, Rect& out) const;
  // {"revision", "boxes": {"key": [x, y, w, h]}, "warnings": [...]}: where everything landed and
  // what looks wrong (cut-off text, elements off screen, unknown types and icons, small targets).
  std::string inspect() const;
  void paintAll();

 private:
  friend class Surface;

  struct Node {
    std::string key;
    Kind kind = Kind::Unknown;
    JsonObjectConst el;
    JsonObjectConst props;
    int16_t parent = -1;
    int16_t region = -1;  // enclosing generative element
    std::vector<int16_t> children;
    Rect box;
    uint32_t hash = 0;
    bool visible = true;
  };

  struct Painted {
    Rect box;
    uint32_t hash;
  };

  struct Image {
    uint16_t w = 0;
    uint16_t h = 0;
    bool mono = false;
    std::vector<uint8_t> data;
    uint32_t usedMs = 0;
  };

  struct Series {
    std::vector<float> points;
    uint32_t lastMs = 0;
    bool started = false;
  };

  struct AssetLoad {
    std::string key;
    uint32_t total = 0;
    std::vector<uint8_t> data;
    uint16_t w = 0;
    uint16_t h = 0;
    uint32_t startedMs = 0;
  };

  // Spec and nodes.
  bool replaceSpec(JsonDocument& next, std::string* error);
  void rebuild();
  void build(JsonObjectConst elements, const std::string& key, const std::string& prefix,
             int16_t parent, int16_t region, uint8_t depth);
  int16_t find(const std::string& key) const;
  void makeTheme();

  // Values.
  DeviceValue resolve(JsonVariantConst v) const;
  std::string text(JsonVariantConst v) const;
  double number(JsonVariantConst v, double fallback) const;
  bool truthy(JsonVariantConst v) const;
  bool lookup(const std::string& path, DeviceValue& out) const;
  bool write(const std::string& path, const DeviceValue& value);
  Color color(JsonVariantConst v, Color fallback) const;
  FontId font(JsonVariantConst size, FontId fallback) const;

  // Layout and paint (AtomUIPaint.cpp).
  struct Size {
    int16_t w;
    int16_t h;
  };
  Size measure(int16_t i, int16_t maxW, int16_t maxH);
  void place(int16_t i, Rect box);
  void placeChildren(int16_t i, Rect inner);
  Rect inner(int16_t i, Rect box) const;
  uint32_t hashNode(int16_t i) const;
  void paint(int16_t i, Surface& s, const Rect& clip);
  void paintNode(int16_t i, Surface& s);
  void paintRegion(const Rect& r);
  void paintGenerativeBusy(int16_t i, Surface& s);
  Rect sliderTrack(int16_t i) const;
  bool animated(int16_t i) const;

  // Input and actions.
  int16_t hit(int16_t i, int16_t x, int16_t y) const;
  bool interactive(int16_t i) const;
  void press(int16_t i, int16_t x, int16_t y, uint32_t nowMs);
  void drag(int16_t x, int16_t y);
  void release(int16_t x, int16_t y, uint32_t nowMs);
  void fire(int16_t i, const char* event, const DeviceValue& value);
  void runAction(JsonObjectConst action, const UiEvent& ev);
  void activate(int16_t i, int16_t x, int16_t y);
  void changeValue(int16_t i, const DeviceValue& value);
  std::string optionValue(JsonVariantConst option) const;
  std::vector<int16_t> focusable() const;

  // Cloud.
  bool send(JsonDocument& frame);
  void ack(JsonObjectConst frame, const std::string& error);
  void requestViews();
  void requestImage(int16_t i);
  void receiveAsset(JsonObjectConst frame);
  Image* image(const std::string& key);
  void trimImages();

  Display& display_;
  UiHost* host_ = nullptr;
  std::string id_;
  JsonDocument doc_;
  std::string local_;  // the sketch's spec, restored by ui.reset
  std::map<std::string, JsonDocument> views_;
  std::vector<std::string> viewsRequested_;
  std::vector<Node> nodes_;
  std::vector<std::string> buildWarnings_;
  std::map<std::string, Painted> painted_;
  std::map<std::string, Image> images_;
  std::vector<std::string> imagesRequested_;
  AssetLoad asset_;
  std::map<std::string, Series> series_;  // sparkline history by element
  std::map<std::string, std::function<void(const UiEvent&)>> actions_;
  std::function<void(const UiEvent&)> onEvent_;
  Theme theme_{};
  DisplayInfo info_;
  uint32_t revision_ = 0;
  std::string error_;
  bool begun_ = false;
  bool dirtySpec_ = true;
  bool fullRepaint_ = true;
  uint32_t lastFrameMs_ = 0;
  uint32_t nowMs_ = 0;
  uint32_t animFrame_ = 0;
  uint16_t* band_ = nullptr;
  uint16_t bandRows_ = 0;

  // Interaction.
  int16_t pressed_ = -1;
  std::string pressedKey_;
  uint32_t pressedAtMs_ = 0;
  bool longFired_ = false;
  bool dragging_ = false;
  double dragValue_ = 0;
  bool touchDown_ = false;
  bool panelTouch_ = false;
  int16_t lastTouchX_ = 0;
  int16_t lastTouchY_ = 0;
  int16_t focus_ = -1;
  std::string focusKey_;
  bool editing_ = false;
  // The generative region waiting for its agent's answer since awaitingMs_.
  std::string awaiting_;
  uint32_t awaitingMs_ = 0;
};

}  // namespace ui
}  // namespace atom

#endif  // ATOM_UI_H
