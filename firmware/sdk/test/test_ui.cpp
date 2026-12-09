// Host tests for the screen runtime: specs, patches, bindings, input, generative regions and
// partial redraws, against a framebuffer display and a fake device.
#include "AtomUI.h"

#include <cassert>
#include <iostream>
#include <map>
#include <string>
#include <vector>

using namespace atom;
using namespace atom::ui;

namespace {

class Framebuffer : public Display {
 public:
  Framebuffer(uint16_t w, uint16_t h, uint8_t depth = 16, bool touch = true, bool keys = false) {
    info_.width = w;
    info_.height = h;
    info_.depth = depth;
    info_.touch = touch;
    info_.keys = keys;
    px.assign(static_cast<size_t>(w) * h, 0x1234);
  }
  DisplayInfo info() const override { return info_; }
  void write(int16_t x, int16_t y, uint16_t w, uint16_t h, const uint16_t* p) override {
    written += static_cast<size_t>(w) * h;
    for (uint16_t r = 0; r < h; ++r) {
      for (uint16_t c = 0; c < w; ++c) px[(y + r) * info_.width + x + c] = p[r * w + c];
    }
  }
  void flush() override { ++flushes; }

  DisplayInfo info_;
  std::vector<uint16_t> px;
  size_t written = 0;
  int flushes = 0;
};

class FakeDevice : public UiHost {
 public:
  std::map<std::string, DeviceValue> values;
  std::vector<std::string> frames;
  std::vector<std::string> calls;
  bool isOnline = true;

  bool readValue(const std::string& name, DeviceValue& out) override {
    auto it = values.find(name);
    if (it == values.end()) return false;
    out = it->second;
    return true;
  }
  bool writeValue(const std::string& name, const DeviceValue& value, std::string*) override {
    values[name] = value;
    return true;
  }
  bool callFunction(const std::string& name, const std::string& arg, std::string*) override {
    calls.push_back(name + "(" + arg + ")");
    return true;
  }
  bool publish(const std::string& name, const std::string& data) override {
    calls.push_back("publish " + name + " " + data);
    return true;
  }
  bool sendFrame(const std::string& json) override {
    frames.push_back(json);
    return true;
  }
  bool online() const override { return isOnline; }

  std::string last(const char* type) const {
    for (size_t i = frames.size(); i-- > 0;) {
      if (frames[i].find(std::string("\"type\":\"") + type + "\"") != std::string::npos) return frames[i];
    }
    return "";
  }
};

const char kSpec[] = R"({
  "root": "app",
  "state": {"tab": "home", "count": 0},
  "elements": {
    "app": {"type": "column", "props": {"padding": 8, "gap": 6}, "children": ["title", "lamp", "more", "pages"]},
    "title": {"type": "text", "props": {"text": {"$state": "/temp", "format": "%.1f C"}}},
    "lamp": {"type": "toggle", "props": {"label": "Lamp", "value": {"$bind": "/lamp"}}},
    "more": {"type": "button", "props": {"label": "More"},
      "on": {"press": [{"action": "set", "path": "/tab", "value": "agent"}, {"action": "call", "function": "blink", "arg": "2"}]}},
    "pages": {"type": "pages", "props": {"active": {"$state": "/tab"}, "grow": 1}, "children": ["home", "agent"]},
    "home": {"type": "text", "props": {"text": "Home page"}},
    "agent": {"type": "generative", "props": {"placeholder": "Ask"}}
  }
})";

void frame(Screen& s, uint32_t& now) {
  now += 120;
  s.loop(now);
}

void tap(Screen& s, const std::string& key, uint32_t& now) {
  Rect b;
  assert(s.elementBox(key, b));
  s.touch(b.x + b.w - 4, b.y + b.h / 2, true, now);
  frame(s, now);
  s.touch(b.x + b.w - 4, b.y + b.h / 2, false, now);
  frame(s, now);
}

JsonDocument parse(const std::string& json) {
  JsonDocument doc;
  assert(!deserializeJson(doc, json));
  return doc;
}

void testLoadRefusesSpecsWithoutARoot() {
  Framebuffer fb(320, 240);
  Screen s(fb);
  std::string error;
  assert(!s.load(R"({"root": "x", "elements": {}})", &error));
  assert(error == "root 'x' is not an element");
  assert(!s.load("{nope", &error));
  assert(s.load(kSpec, &error));
}

void testBindingsWriteTheDeviceAndActionsRunLocally() {
  Framebuffer fb(320, 240);
  FakeDevice dev;
  dev.values["lamp"] = DeviceValue(false);
  dev.values["temp"] = DeviceValue(21.46);
  Screen s(fb);
  s.attach(&dev);
  assert(s.load(kSpec));
  s.begin();
  uint32_t now = 0;
  frame(s, now);

  tap(s, "lamp", now);
  assert(dev.values["lamp"].boolVal);  // the toggle wrote the device's own variable
  tap(s, "lamp", now);
  assert(!dev.values["lamp"].boolVal);

  // The button sets screen state (reported to Atom) and calls a device function.
  Rect agent;
  assert(!s.elementBox("agent", agent));  // the agent page is hidden
  tap(s, "more", now);
  assert(s.get("/tab").stringVal == "agent");
  assert(dev.calls.size() == 1 && dev.calls[0] == "blink(2)");
  assert(dev.last("ui.state").find("\"path\":\"/tab\",\"value\":\"agent\"") != std::string::npos);
  assert(s.elementBox("agent", agent) && agent.h > 0);
  assert(dev.last("ui.event").empty());  // nothing outside a generative region goes to Atom
}

void testPatchesApplyInOrderOrNotAtAll() {
  Framebuffer fb(320, 240);
  FakeDevice dev;
  Screen s(fb);
  s.attach(&dev);
  assert(s.load(kSpec));
  s.begin();
  uint32_t now = 0;
  frame(s, now);

  // Insert a child between two others: ArduinoJson only appends, so this moves the tail.
  JsonDocument patch = parse(R"({"type": "ui.patch", "display": "main", "revision": 1, "request_id": "r1", "ops": [
    {"op": "add", "path": "/elements/note", "value": {"type": "text", "props": {"text": "Note"}}},
    {"op": "add", "path": "/elements/app/children/1", "value": "note"},
    {"op": "replace", "path": "/elements/title/props/text", "value": "Hello"}]})");
  assert(s.handleFrame(patch.as<JsonObjectConst>()));
  assert(s.revision() == 1);
  assert(dev.last("ui.ack").find("\"request_id\":\"r1\",\"revision\":1}") != std::string::npos);
  JsonDocument spec = parse(s.spec());
  assert(spec["elements"]["app"]["children"][1] == "note");
  assert(spec["elements"]["app"]["children"][2] == "lamp");
  assert(spec["elements"]["title"]["props"]["text"] == "Hello");

  // A failing op leaves the spec as it was, and the device says why.
  JsonDocument bad = parse(R"({"type": "ui.patch", "revision": 2, "ops": [
    {"op": "replace", "path": "/elements/title/props/text", "value": "Changed"},
    {"op": "remove", "path": "/elements/ghost"}]})");
  s.handleFrame(bad.as<JsonObjectConst>());
  assert(s.revision() == 1);
  assert(dev.last("ui.ack").find("op 2 (remove /elements/ghost): nothing at the path") != std::string::npos);
  assert(parse(s.spec())["elements"]["title"]["props"]["text"] == "Hello");

  // A patch that skips a revision is refused, so Atom sends the whole spec instead.
  JsonDocument skip = parse(R"({"type": "ui.patch", "revision": 5, "ops": []})");
  s.handleFrame(skip.as<JsonObjectConst>());
  assert(s.revision() == 1);
  assert(dev.last("ui.ack").find("stale revision: the device is at 1") != std::string::npos);

  // A patch that would orphan the root is refused like any invalid spec.
  JsonDocument orphan = parse(R"({"type": "ui.patch", "revision": 2, "ops": [{"op": "remove", "path": "/elements/app"}]})");
  s.handleFrame(orphan.as<JsonObjectConst>());
  assert(s.revision() == 1);

  // Frames for another display are not this screen's.
  JsonDocument other = parse(R"({"type": "ui.reset", "display": "aux"})");
  assert(!s.handleFrame(other.as<JsonObjectConst>()));

  JsonDocument reset = parse(R"({"type": "ui.reset", "display": "main", "revision": 2})");
  s.handleFrame(reset.as<JsonObjectConst>());
  assert(s.revision() == 2);
  assert(parse(s.spec())["elements"]["title"]["props"]["text"]["$state"] == "/temp");
}

void testGenerativeRegionsReportToAtomAndWait() {
  Framebuffer fb(320, 240);
  FakeDevice dev;
  Screen s(fb);
  s.attach(&dev);
  assert(s.load(kSpec));
  s.set("/tab", DeviceValue("agent"));
  s.begin();
  uint32_t now = 0;
  frame(s, now);

  JsonDocument fill = parse(R"({"type": "ui.patch", "revision": 1, "ops": [
    {"op": "add", "path": "/elements/agent.yes", "value": {"type": "button", "props": {"label": "Yes"}}},
    {"op": "add", "path": "/elements/agent/children", "value": ["agent.yes"]}]})");
  s.handleFrame(fill.as<JsonObjectConst>());
  frame(s, now);

  const size_t before = fb.written;
  tap(s, "agent.yes", now);
  const std::string ev = dev.last("ui.event");
  assert(ev.find("\"element\":\"agent.yes\",\"event\":\"press\"") != std::string::npos);
  assert(ev.find("\"region\":\"agent\",\"revision\":1") != std::string::npos);

  // While the agent thinks, the region's spinner animates on every frame...
  size_t spun = fb.written;
  frame(s, now);
  assert(fb.written > spun);
  // ...and stops once its answer arrives.
  JsonDocument answer = parse(R"({"type": "ui.patch", "revision": 2, "ops": [
    {"op": "replace", "path": "/elements/agent.yes/props/label", "value": "Done"}]})");
  s.handleFrame(answer.as<JsonObjectConst>());
  frame(s, now);
  frame(s, now);
  spun = fb.written;
  frame(s, now);
  assert(fb.written == spun);
  assert(before < fb.written);
}

void testOnlyChangedElementsAreRedrawn() {
  Framebuffer fb(320, 240);
  FakeDevice dev;
  dev.values["temp"] = DeviceValue(20.0);
  Screen s(fb);
  s.attach(&dev);
  assert(s.load(kSpec));
  s.begin();
  uint32_t now = 0;
  frame(s, now);
  assert(fb.written == 320u * 240u);  // the first frame paints everything

  fb.written = 0;
  frame(s, now);
  assert(fb.written == 0);  // nothing changed, nothing drawn

  dev.values["temp"] = DeviceValue(23.5);
  frame(s, now);
  Rect title;
  assert(s.elementBox("title", title));
  assert(fb.written == static_cast<size_t>(title.w) * title.h);  // just the title's box
}

void testKeysMoveFocusAndPress() {
  Framebuffer fb(128, 64, 1, false, true);
  FakeDevice dev;
  dev.values["lamp"] = DeviceValue(false);
  Screen s(fb);
  s.attach(&dev);
  assert(s.load(R"({"root": "c", "elements": {
    "c": {"type": "column", "children": ["lamp", "level"]},
    "lamp": {"type": "toggle", "props": {"label": "Lamp", "value": {"$bind": "/lamp"}}},
    "level": {"type": "stepper", "props": {"value": {"$bind": "/level"}, "min": 0, "max": 3}}}})"));
  s.begin();
  uint32_t now = 0;
  frame(s, now);

  s.key(Key::Next);    // focus the toggle
  s.key(Key::Select);  // flip it
  assert(dev.values["lamp"].boolVal);
  s.key(Key::Next);    // focus the stepper
  s.key(Key::Select);  // edit it
  for (int i = 0; i < 5; ++i) s.key(Key::Next);
  assert(s.get("/level").intVal == 3 || s.get("/level").doubleVal == 3);  // clamped to max
  s.key(Key::Back);  // stop editing
  s.key(Key::Next);  // wraps to the toggle
  s.key(Key::Select);
  assert(!dev.values["lamp"].boolVal);

  // A monochrome panel only ever gets black and white.
  frame(s, now);
  for (uint16_t p : fb.px) assert(p == 0x0000 || p == 0xffff);
}

void testInspectReportsWhatDoesNotFit() {
  Framebuffer fb(128, 64, 1);
  Screen s(fb);
  assert(s.load(R"({"root": "c", "elements": {
    "c": {"type": "column", "children": ["a", "b", "x"]},
    "a": {"type": "text", "props": {"text": "A rather long line of text that wraps", "lines": 1}},
    "b": {"type": "icon", "props": {"name": "nonsense"}},
    "x": {"type": "fancy"}}})"));
  s.begin();
  s.layoutNow(0);
  JsonDocument report = parse(s.inspect());
  std::string all;
  for (JsonVariantConst w : report["warnings"].as<JsonArrayConst>()) all += std::string(w.as<const char*>()) + "\n";
  assert(all.find("a: text does not fit") != std::string::npos);
  assert(all.find("b: no icon named 'nonsense'") != std::string::npos);
  assert(all.find("x: unknown type 'fancy'") != std::string::npos);
}

}  // namespace

int main() {
  testLoadRefusesSpecsWithoutARoot();
  testBindingsWriteTheDeviceAndActionsRunLocally();
  testPatchesApplyInOrderOrNotAtAll();
  testGenerativeRegionsReportToAtomAndWait();
  testOnlyChangedElementsAreRedrawn();
  testKeysMoveFocusAndPress();
  testInspectReportsWhatDoesNotFit();
  std::cout << "test_ui: all passed\n";
  return 0;
}
