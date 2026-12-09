// The screen runtime built for WebAssembly, so Atom's server and console show a spec exactly as a
// device draws it: the same layout, fonts and pixels. tools/build_preview.sh builds it into
// resources/wasm/atom-ui.wasm.
//
// One screen at a time: create it with a display, load a spec, feed it variable values, touches,
// keys and cloud frames, and read back its RGB565 pixels and the frames it would send.

#include <cstdlib>
#include <cstring>
#include <string>
#include <vector>

#include "AtomUI.h"

using namespace atom;
using namespace atom::ui;

#if defined(__wasm__)
#define ATOM_EXPORT(name) __attribute__((export_name(name)))
#else
#define ATOM_EXPORT(name)
#endif

namespace {

class FrameDisplay : public Display {
 public:
  DisplayInfo info_;
  std::string kind_;
  std::vector<uint16_t> pixels;

  DisplayInfo info() const override { return info_; }
  void write(int16_t x, int16_t y, uint16_t w, uint16_t h, const uint16_t* px) override {
    for (uint16_t r = 0; r < h; ++r) {
      const int16_t yy = y + r;
      if (yy < 0 || yy >= info_.height) continue;
      for (uint16_t c = 0; c < w; ++c) {
        const int16_t xx = x + c;
        if (xx < 0 || xx >= info_.width) continue;
        uint16_t v = px[r * w + c];
        // A monochrome panel lights a pixel or not.
        if (info_.depth == 1) {
          const uint32_t l = ((v >> 11) & 0x1f) * 8 * 299 + ((v >> 5) & 0x3f) * 4 * 587 + (v & 0x1f) * 8 * 114;
          v = l >= 128000 ? 0xffff : 0x0000;
        }
        pixels[yy * info_.width + xx] = v;
      }
    }
  }
};

// Values the page supplies, and a record of everything the screen asks the device or Atom to do.
class PreviewHost : public UiHost {
 public:
  JsonDocument values;
  JsonDocument sent;

  PreviewHost() { sent.to<JsonArray>(); }

  bool readValue(const std::string& name, DeviceValue& out) override {
    JsonVariantConst v = values[name];
    if (v.isNull()) return false;
    if (v.is<bool>()) {
      out = DeviceValue(v.as<bool>());
    } else if (v.is<long long>()) {
      out = DeviceValue(v.as<long long>());
    } else if (v.is<double>()) {
      out = DeviceValue(v.as<double>());
    } else if (v.is<const char*>()) {
      out = DeviceValue(v.as<const char*>());
    } else {
      out = DeviceValue(toJson(v));
    }
    return true;
  }

  bool writeValue(const std::string& name, const DeviceValue& value, std::string*) override {
    JsonDocument v;
    if (parseJson(v, value.toJson().c_str())) return false;
    values[name] = v.as<JsonVariantConst>();
    JsonObject f = sent.add<JsonObject>();
    f["type"] = "variable.write";
    f["key"] = name;
    f["value"] = v.as<JsonVariantConst>();
    return true;
  }

  bool callFunction(const std::string& name, const std::string& arg, std::string*) override {
    JsonObject f = sent.add<JsonObject>();
    f["type"] = "function.call";
    f["name"] = name;
    f["arg"] = arg;
    return true;
  }

  bool publish(const std::string& name, const std::string& data) override {
    JsonObject f = sent.add<JsonObject>();
    f["type"] = "publish";
    f["name"] = name;
    f["data"] = data;
    return true;
  }

  bool sendFrame(const std::string& json) override {
    JsonDocument f;
    if (!parseJson(f, json.c_str())) sent.add(f.as<JsonVariantConst>());
    return true;
  }

  bool online() const override { return true; }
};

FrameDisplay* display = nullptr;
Screen* screen = nullptr;
PreviewHost* host = nullptr;
std::string out;

std::string text(const char* p, size_t n) { return std::string(p ? p : "", n); }

}  // namespace

extern "C" {

ATOM_EXPORT("atom_alloc") void* atom_alloc(size_t n) { return malloc(n ? n : 1); }
ATOM_EXPORT("atom_free") void atom_free(void* p) { free(p); }

// {"width":320,"height":240,"depth":16,"touch":true,"keys":false,"kind":"tft"}
ATOM_EXPORT("atom_ui_create") int atom_ui_create(const char* opts, size_t len) {
  JsonDocument o;
  if (parseJson(o, text(opts, len).c_str())) return -1;
  delete screen;
  delete display;
  delete host;
  display = new FrameDisplay();
  host = new PreviewHost();
  display->info_.width = o["width"] | 320;
  display->info_.height = o["height"] | 240;
  display->info_.depth = o["depth"] | 16;
  display->info_.touch = o["touch"] | false;
  display->info_.keys = o["keys"] | false;
  display->kind_ = o["kind"] | "tft";
  display->info_.kind = display->kind_.c_str();
  if (display->info_.width == 0 || display->info_.height == 0 || display->info_.width > 2048 ||
      display->info_.height > 2048) {
    return -1;
  }
  display->pixels.assign(static_cast<size_t>(display->info_.width) * display->info_.height, 0);
  screen = new Screen(*display, o["id"] | "main");
  screen->attach(host);
  return 0;
}

// 0, or -1 with the reason in atom_ui_error().
ATOM_EXPORT("atom_ui_load") int atom_ui_load(const char* spec, size_t len) {
  if (!screen) return -1;
  std::string error;
  if (!screen->load(text(spec, len), &error)) {
    out = error;
    return -1;
  }
  screen->begin();
  return 0;
}

ATOM_EXPORT("atom_ui_values") void atom_ui_values(const char* json, size_t len) {
  if (!host) return;
  JsonDocument v;
  if (parseJson(v, text(json, len).c_str()) || !v.is<JsonObjectConst>()) return;
  for (JsonPairConst kv : v.as<JsonObjectConst>()) host->values[kv.key()] = kv.value();
}

ATOM_EXPORT("atom_ui_frame") void atom_ui_frame(uint32_t nowMs) {
  if (!screen) return;
  screen->loop(nowMs);
}

ATOM_EXPORT("atom_ui_touch") void atom_ui_touch(int x, int y, int down, uint32_t nowMs) {
  if (screen) screen->touch(static_cast<int16_t>(x), static_cast<int16_t>(y), down != 0, nowMs);
}

// 0 next, 1 previous, 2 select, 3 back.
ATOM_EXPORT("atom_ui_key") void atom_ui_key(int k) {
  if (screen && k >= 0 && k <= 3) screen->key(static_cast<Key>(k));
}

// A ui.* frame from Atom, such as ui.patch. Returns what the screen answered.
ATOM_EXPORT("atom_ui_receive") const char* atom_ui_receive(const char* json, size_t len) {
  JsonDocument f;
  out.clear();
  if (!screen || parseJson(f, text(json, len).c_str())) return out.c_str();
  screen->handleFrame(f.as<JsonObjectConst>());
  return out.c_str();
}

ATOM_EXPORT("atom_ui_pixels") const uint16_t* atom_ui_pixels() {
  return display ? display->pixels.data() : nullptr;
}

// The frames and device actions since the last call, as a JSON array.
ATOM_EXPORT("atom_ui_sent") const char* atom_ui_sent() {
  out = host ? toJson(host->sent.as<JsonVariantConst>()) : "[]";
  if (host) host->sent.to<JsonArray>();
  return out.c_str();
}

// {"spec": ..., "revision": n, "boxes": {"key": [x, y, w, h]}, "warnings": ["..."]}
ATOM_EXPORT("atom_ui_inspect") const char* atom_ui_inspect() {
  out = screen ? screen->inspect() : "{}";
  return out.c_str();
}

ATOM_EXPORT("atom_ui_error") const char* atom_ui_error() { return out.c_str(); }

}  // extern "C"
