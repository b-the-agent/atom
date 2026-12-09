// The screen runtime's spec, values, input, actions and cloud frames. Layout and drawing are in
// AtomUIPaint.cpp.

#include "AtomUI.h"

#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>

namespace atom {
namespace ui {

namespace {

constexpr size_t kMaxNodes = 400;
constexpr uint8_t kMaxDepth = 24;
constexpr uint32_t kLongPressMs = 600;
constexpr uint32_t kAwaitTimeoutMs = 15000;
constexpr uint32_t kAssetTimeoutMs = 10000;
#ifndef ATOM_UI_IMAGE_CACHE
#if defined(ESP32) || !defined(ARDUINO)
#define ATOM_UI_IMAGE_CACHE (64UL * 1024UL)
#else
#define ATOM_UI_IMAGE_CACHE (12UL * 1024UL)
#endif
#endif

struct KindName {
  Kind kind;
  const char* name;
};

const KindName kKinds[] = {
    {Kind::Column, "column"},       {Kind::Row, "row"},           {Kind::Stack, "stack"},
    {Kind::Grid, "grid"},           {Kind::Pages, "pages"},       {Kind::Text, "text"},
    {Kind::Icon, "icon"},           {Kind::Image, "image"},       {Kind::Stat, "stat"},
    {Kind::Progress, "progress"},   {Kind::Gauge, "gauge"},       {Kind::Sparkline, "sparkline"},
    {Kind::Divider, "divider"},     {Kind::Spacer, "spacer"},     {Kind::Badge, "badge"},
    {Kind::Button, "button"},       {Kind::Toggle, "toggle"},     {Kind::Slider, "slider"},
    {Kind::Stepper, "stepper"},     {Kind::Segmented, "segmented"},
    {Kind::Generative, "generative"}, {Kind::Slot, "slot"},
};

DeviceValue fromJson(JsonVariantConst v) {
  if (v.isNull()) return DeviceValue();
  if (v.is<bool>()) return DeviceValue(v.as<bool>());
  if (v.is<long long>()) return DeviceValue(v.as<long long>());
  if (v.is<double>()) return DeviceValue(v.as<double>());
  if (v.is<const char*>()) return DeviceValue(v.as<const char*>());
  return DeviceValue(toJson(v));
}

// A template so a member proxy for a key that does not exist yet (frame["value"]) creates it;
// converting the proxy to JsonVariant first gives a null variant that drops the write.
template <typename Dst>
void setJson(Dst dst, const DeviceValue& v) {
  switch (v.type) {
    case ValueType::Null:
      dst.clear();
      dst.set(nullptr);
      break;
    case ValueType::Int:
      dst.set(static_cast<long long>(v.intVal));
      break;
    case ValueType::Double:
      dst.set(v.doubleVal);
      break;
    case ValueType::Bool:
      dst.set(v.boolVal);
      break;
    case ValueType::String:
      dst.set(v.stringVal);
      break;
  }
}

bool isNumber(const DeviceValue& v, double& out) {
  if (v.type == ValueType::Int) {
    out = static_cast<double>(v.intVal);
    return true;
  }
  if (v.type == ValueType::Double) {
    out = v.doubleVal;
    return true;
  }
  if (v.type == ValueType::String) {
    return v.to(out);
  }
  return false;
}

// "/a/b~1c" -> {"a", "b/c"}
std::vector<std::string> pointer(const std::string& path) {
  std::vector<std::string> out;
  if (path.empty()) return out;
  size_t i = path[0] == '/' ? 1 : 0;
  std::string cur;
  for (; i <= path.size(); ++i) {
    if (i == path.size() || path[i] == '/') {
      out.push_back(cur);
      cur.clear();
      continue;
    }
    if (path[i] == '~' && i + 1 < path.size()) {
      cur += path[i + 1] == '1' ? '/' : '~';
      ++i;
      continue;
    }
    cur += path[i];
  }
  return out;
}

bool arrayIndex(const std::string& token, size_t size, bool allowEnd, size_t& out) {
  if (token == "-") {
    out = size;
    return allowEnd;
  }
  if (token.empty() || token.size() > 5) return false;
  size_t v = 0;
  for (char c : token) {
    if (c < '0' || c > '9') return false;
    v = v * 10 + static_cast<size_t>(c - '0');
  }
  if (token.size() > 1 && token[0] == '0') return false;
  out = v;
  return allowEnd ? v <= size : v < size;
}

bool hasKey(JsonObjectConst obj, const std::string& key) {
  for (JsonPairConst kv : obj) {
    if (key == kv.key().c_str()) return true;
  }
  return false;
}

JsonVariant walk(JsonVariant root, const std::vector<std::string>& tokens, size_t count) {
  JsonVariant cur = root;
  for (size_t i = 0; i < count; ++i) {
    if (cur.is<JsonObject>()) {
      if (!hasKey(cur.as<JsonObjectConst>(), tokens[i])) return JsonVariant();
      cur = cur.as<JsonObject>()[tokens[i]];
    } else if (cur.is<JsonArray>()) {
      JsonArray arr = cur.as<JsonArray>();
      size_t idx = 0;
      if (!arrayIndex(tokens[i], arr.size(), false, idx)) return JsonVariant();
      cur = arr[idx];
    } else {
      return JsonVariant();
    }
  }
  return cur;
}

// Inserts a copy of `value` at `index` of `arr`; ArduinoJson only appends, so the tail moves.
void insertAt(JsonArray arr, size_t index, JsonVariantConst value) {
  JsonDocument tail;
  JsonArray rest = tail.to<JsonArray>();
  while (arr.size() > index) {
    rest.add(arr[index]);
    arr.remove(index);
  }
  arr.add(value);
  for (JsonVariantConst v : rest) arr.add(v);
}

bool patchAdd(JsonVariant root, const std::vector<std::string>& t, JsonVariantConst value,
              std::string& error) {
  if (t.empty()) {
    error = "cannot add at the root";
    return false;
  }
  JsonVariant parent = walk(root, t, t.size() - 1);
  if (parent.is<JsonObject>()) {
    parent.as<JsonObject>()[t.back()].set(value);
    return true;
  }
  if (parent.is<JsonArray>()) {
    JsonArray arr = parent.as<JsonArray>();
    size_t idx = 0;
    if (!arrayIndex(t.back(), arr.size(), true, idx)) {
      error = "bad array index " + t.back();
      return false;
    }
    if (idx == arr.size()) {
      arr.add(value);
    } else {
      insertAt(arr, idx, value);
    }
    return true;
  }
  error = "no parent for the path";
  return false;
}

bool patchRemove(JsonVariant root, const std::vector<std::string>& t, std::string& error) {
  if (t.empty()) {
    error = "cannot remove the root";
    return false;
  }
  JsonVariant parent = walk(root, t, t.size() - 1);
  if (parent.is<JsonObject>()) {
    JsonObject obj = parent.as<JsonObject>();
    if (!hasKey(obj, t.back())) {
      error = "nothing at the path";
      return false;
    }
    obj.remove(t.back());
    return true;
  }
  if (parent.is<JsonArray>()) {
    JsonArray arr = parent.as<JsonArray>();
    size_t idx = 0;
    if (!arrayIndex(t.back(), arr.size(), false, idx)) {
      error = "bad array index " + t.back();
      return false;
    }
    arr.remove(idx);
    return true;
  }
  error = "nothing at the path";
  return false;
}

bool exists(JsonVariant root, const std::vector<std::string>& t) {
  if (t.empty()) return true;
  JsonVariant parent = walk(root, t, t.size() - 1);
  if (parent.is<JsonObject>()) return hasKey(parent.as<JsonObjectConst>(), t.back());
  if (parent.is<JsonArray>()) {
    size_t idx = 0;
    return arrayIndex(t.back(), parent.as<JsonArray>().size(), false, idx);
  }
  return false;
}

// RFC 6902 on an ArduinoJson document. Ops apply in order; the caller discards the copy on error.
bool applyPatch(JsonDocument& doc, JsonArrayConst ops, std::string& error) {
  JsonVariant root = doc.as<JsonVariant>();
  size_t n = 0;
  for (JsonObjectConst op : ops) {
    ++n;
    const std::string kind = op["op"] | "";
    const std::vector<std::string> path = pointer(op["path"] | "");
    std::string why;
    bool ok = false;
    if (kind == "add") {
      ok = patchAdd(root, path, op["value"], why);
    } else if (kind == "remove") {
      ok = patchRemove(root, path, why);
    } else if (kind == "replace") {
      ok = exists(root, path) || (why = "nothing at the path", false);
      if (ok) {
        if (path.empty()) {
          why = "cannot replace the root";
          ok = false;
        } else {
          walk(root, path, path.size()).set(op["value"]);
        }
      }
    } else if (kind == "move" || kind == "copy") {
      const std::vector<std::string> from = pointer(op["from"] | "");
      if (!exists(root, from) || from.empty()) {
        why = "nothing at from";
      } else {
        JsonDocument value;
        value.set(walk(root, from, from.size()));
        ok = (kind == "copy" || patchRemove(root, from, why)) &&
             patchAdd(root, path, value.as<JsonVariantConst>(), why);
      }
    } else if (kind == "test") {
      ok = exists(root, path) &&
           toJson(walk(root, path, path.size())) == toJson(op["value"]);
      if (!ok) why = "test failed";
    } else {
      why = "unknown op '" + kind + "'";
    }
    if (!ok) {
      error = "op " + std::to_string(n) + " (" + kind + " " + std::string(op["path"] | "") +
              "): " + why;
      return false;
    }
  }
  return true;
}

}  // namespace

// Formats one value with a printf-style pattern such as "%.1f °C" without handing the pattern to
// printf: only %d, %i, %f, %s and %% with flags, width and precision are read.
std::string formatValue(const std::string& fmt, const DeviceValue& value) {
  std::string out;
  for (size_t i = 0; i < fmt.size(); ++i) {
    if (fmt[i] != '%') {
      out += fmt[i];
      continue;
    }
    if (i + 1 < fmt.size() && fmt[i + 1] == '%') {
      out += '%';
      ++i;
      continue;
    }
    size_t j = i + 1;
    std::string spec = "%";
    while (j < fmt.size() && strchr("-+ 0", fmt[j]) && spec.size() < 4) spec += fmt[j++];
    while (j < fmt.size() && isdigit(static_cast<unsigned char>(fmt[j])) && spec.size() < 6) {
      spec += fmt[j++];
    }
    if (j < fmt.size() && fmt[j] == '.') {
      spec += fmt[j++];
      while (j < fmt.size() && isdigit(static_cast<unsigned char>(fmt[j])) && spec.size() < 8) {
        spec += fmt[j++];
      }
    }
    if (j >= fmt.size()) {
      out += fmt.substr(i);
      break;
    }
    const char conv = fmt[j];
    char buf[48];
    double num = 0;
    if ((conv == 'd' || conv == 'i') && isNumber(value, num)) {
      spec += "lld";
      snprintf(buf, sizeof(buf), spec.c_str(), static_cast<long long>(std::llround(num)));
      out += buf;
    } else if (conv == 'f' && isNumber(value, num)) {
      spec += 'f';
      snprintf(buf, sizeof(buf), spec.c_str(), num);
      out += buf;
    } else if (conv == 's' || conv == 'd' || conv == 'i' || conv == 'f') {
      out += value.isNull() ? "--" : value.toText();
    } else {
      out += fmt.substr(i, j - i + 1);
    }
    i = j;
  }
  return out;
}

// Numbers as people read them: 21, 21.5, 0.25; at most two decimals.
std::string plainText(const DeviceValue& v) {
  if (v.type == ValueType::Double) {
    if (std::isnan(v.doubleVal)) return "--";
    char buf[32];
    snprintf(buf, sizeof(buf), "%.2f", v.doubleVal);
    std::string s(buf);
    while (!s.empty() && s.back() == '0') s.pop_back();
    if (!s.empty() && s.back() == '.') s.pop_back();
    if (s == "-0") s = "0";
    return s;
  }
  return v.toText();
}

static int hexDigit(char c) {
  if (c >= '0' && c <= '9') return c - '0';
  if (c >= 'a' && c <= 'f') return c - 'a' + 10;
  if (c >= 'A' && c <= 'F') return c - 'A' + 10;
  return -1;
}

Rect Rect::intersect(const Rect& o) const {
  const int16_t l = std::max(x, o.x);
  const int16_t t = std::max(y, o.y);
  const int16_t r = std::min(right(), o.right());
  const int16_t b = std::min(bottom(), o.bottom());
  if (r <= l || b <= t) return Rect{};
  return Rect{l, t, static_cast<int16_t>(r - l), static_cast<int16_t>(b - t)};
}

Rect Rect::unite(const Rect& o) const {
  if (empty()) return o;
  if (o.empty()) return *this;
  const int16_t l = std::min(x, o.x);
  const int16_t t = std::min(y, o.y);
  const int16_t r = std::max(right(), o.right());
  const int16_t b = std::max(bottom(), o.bottom());
  return Rect{l, t, static_cast<int16_t>(r - l), static_cast<int16_t>(b - t)};
}

const char* kindName(Kind kind) {
  for (const KindName& k : kKinds) {
    if (k.kind == kind) return k.name;
  }
  return "unknown";
}

Kind kindFromName(const char* name) {
  if (!name) return Kind::Unknown;
  for (const KindName& k : kKinds) {
    if (strcmp(k.name, name) == 0) return k.kind;
  }
  return Kind::Unknown;
}

bool parseHexColor(const char* s, uint32_t& rgb) {
  if (!s || *s != '#') return false;
  const size_t n = strlen(s + 1);
  if (n != 3 && n != 6) return false;
  uint32_t v = 0;
  for (size_t i = 1; i <= n; ++i) {
    const int d = hexDigit(s[i]);
    if (d < 0) return false;
    v = (v << 4) | static_cast<uint32_t>(d);
    if (n == 3) v = (v << 4) | static_cast<uint32_t>(d);
  }
  rgb = v;
  return true;
}

Screen::Screen(Display& display, const char* id) : display_(display), id_(id ? id : "main") {
  info_ = display_.info();
  makeTheme();
}

Screen::~Screen() { delete[] band_; }

bool Screen::load(const char* json, std::string* error) {
  JsonDocument next;
  if (parseJson(next, json ? json : "")) {
    if (error) *error = "spec is not valid JSON";
    return false;
  }
  if (!replaceSpec(next, error)) return false;
  local_ = json;
  revision_ = 0;
  return true;
}

bool Screen::replaceSpec(JsonDocument& next, std::string* error) {
  std::string why;
  if (next.overflowed()) {
    // A copy or op that ran out of memory leaves a truncated document that may still look valid.
    why = "out of memory for the spec";
  } else if (!next["elements"].is<JsonObjectConst>()) {
    why = "spec needs an elements object";
  } else if (!next["root"].is<const char*>()) {
    why = "spec needs a root";
  } else if (!next["elements"][next["root"].as<const char*>()].is<JsonObjectConst>()) {
    why = std::string("root '") + next["root"].as<const char*>() + "' is not an element";
  }
  if (!why.empty()) {
    if (error) *error = why;
    error_ = why;
    return false;
  }
  if (!next["state"].is<JsonObject>()) next["state"].to<JsonObject>();
  doc_ = std::move(next);
  doc_.shrinkToFit();
  makeTheme();
  dirtySpec_ = true;
  fullRepaint_ = true;
  error_.clear();
  return true;
}

void Screen::begin() {
  info_ = display_.info();
  makeTheme();
  display_.begin();
  display_.brightness(theme_.brightness);
  const uint16_t width = std::max<uint16_t>(1, info_.width);
  // Strips of about 8 KB: a 320-pixel row is 640 bytes, so 12 rows a strip.
  bandRows_ = static_cast<uint16_t>(std::max(1, std::min<int>(info_.height, 4096 / width)));
  delete[] band_;
  band_ = new uint16_t[static_cast<size_t>(width) * bandRows_];
  begun_ = true;
  fullRepaint_ = true;
}

int16_t Screen::find(const std::string& key) const {
  for (size_t i = 0; i < nodes_.size(); ++i) {
    if (nodes_[i].key == key) return static_cast<int16_t>(i);
  }
  return -1;
}

void Screen::rebuild() {
  nodes_.clear();
  buildWarnings_.clear();
  JsonObjectConst elements = doc_["elements"];
  const char* root = doc_["root"] | "";
  build(elements, root, "", -1, -1, 0);
  pressed_ = pressedKey_.empty() ? -1 : find(pressedKey_);
  focus_ = focusKey_.empty() ? -1 : find(focusKey_);
  if (pressed_ < 0) pressedKey_.clear();
  // Forget views no slot shows any more, so swapping layouts doesn't fill the heap.
  for (auto it = views_.begin(); it != views_.end();) {
    const bool used = std::any_of(nodes_.begin(), nodes_.end(), [&](const Node& n) {
      return n.kind == Kind::Slot && it->first == (n.props["name"] | "");
    });
    it = used ? std::next(it) : views_.erase(it);
  }
  requestViews();
}

void Screen::build(JsonObjectConst elements, const std::string& key, const std::string& prefix,
                   int16_t parent, int16_t region, uint8_t depth) {
  if (depth > kMaxDepth || nodes_.size() >= kMaxNodes) {
    buildWarnings_.push_back(prefix + key + ": too deep or too many elements; not drawn");
    return;
  }
  JsonObjectConst el = elements[key];
  if (el.isNull()) {
    buildWarnings_.push_back(prefix + key + ": no such element" +
                             (parent >= 0 ? " (a child of " + nodes_[parent].key + ")" : ""));
    return;
  }
  const int16_t index = static_cast<int16_t>(nodes_.size());
  Node node;
  node.key = prefix + key;
  node.kind = kindFromName(el["type"] | "");
  node.el = el;
  node.props = el["props"];
  node.parent = parent;
  node.region = region;
  nodes_.push_back(node);
  if (parent >= 0) nodes_[parent].children.push_back(index);

  const int16_t childRegion = node.kind == Kind::Generative ? index : region;
  if (node.kind == Kind::Slot) {
    const std::string name = node.props["name"] | "";
    auto it = views_.find(name);
    if (it != views_.end()) {
      JsonObjectConst view = it->second.as<JsonObjectConst>();
      build(view["elements"], view["root"] | "", prefix + name + "/", index, childRegion, depth + 1);
    }
    return;
  }
  for (JsonVariantConst child : el["children"].as<JsonArrayConst>()) {
    if (child.is<const char*>()) {
      build(elements, child.as<const char*>(), prefix, index, childRegion, depth + 1);
    }
  }
}

// ---- Values ----

bool Screen::lookup(const std::string& path, DeviceValue& out) const {
  const std::vector<std::string> t = pointer(path);
  if (t.empty()) return false;
  JsonVariantConst cur = doc_["state"];
  bool found = true;
  for (const std::string& token : t) {
    size_t idx = 0;
    if (cur.is<JsonObjectConst>() && hasKey(cur.as<JsonObjectConst>(), token)) {
      cur = cur[token];
    } else if (cur.is<JsonArrayConst>() && arrayIndex(token, cur.size(), false, idx)) {
      cur = cur[idx];
    } else {
      found = false;
      break;
    }
  }
  if (found) {
    out = fromJson(cur);
    return true;
  }
  if (t.size() == 1 && host_) return host_->readValue(t[0], out);
  return false;
}

bool Screen::write(const std::string& path, const DeviceValue& value) {
  const std::vector<std::string> t = pointer(path);
  if (t.empty()) return false;
  JsonObject state = doc_["state"].as<JsonObject>();
  if (t.size() == 1 && host_ && !hasKey(state, t[0])) {
    DeviceValue current;
    if (host_->readValue(t[0], current)) {
      std::string error;
      if (!host_->writeValue(t[0], value, &error)) {
        error_ = t[0] + ": " + error;
        return false;
      }
      return true;
    }
  }
  JsonVariant cur = state;
  for (size_t i = 0; i + 1 < t.size(); ++i) {
    if (!cur[t[i]].is<JsonObject>()) cur[t[i]].to<JsonObject>();
    cur = cur[t[i]];
  }
  if (fromJson(cur[t.back()]) == value) return true;
  setJson(cur[t.back()], value);
  dirtySpec_ = true;

  JsonDocument frame;
  frame["type"] = "ui.state";
  frame["display"] = id_;
  frame["path"] = path;
  setJson(frame["value"], value);
  send(frame);
  return true;
}

bool Screen::set(const std::string& path, const DeviceValue& value) { return write(path, value); }

DeviceValue Screen::get(const std::string& path) const {
  DeviceValue v;
  lookup(path, v);
  return v;
}

DeviceValue Screen::resolve(JsonVariantConst v) const {
  if (v.is<JsonObjectConst>()) {
    JsonObjectConst obj = v.as<JsonObjectConst>();
    const char* path = obj["$state"] | obj["$bind"] | static_cast<const char*>(nullptr);
    if (path) {
      DeviceValue out;
      if (!lookup(path, out)) out = obj["default"].isNull() ? DeviceValue() : fromJson(obj["default"]);
      const char* fmt = obj["format"] | static_cast<const char*>(nullptr);
      if (fmt) return DeviceValue(formatValue(fmt, out));
      return out;
    }
  }
  return fromJson(v);
}

std::string Screen::text(JsonVariantConst v) const {
  if (v.is<const char*>()) return v.as<const char*>();
  return plainText(resolve(v));
}

double Screen::number(JsonVariantConst v, double fallback) const {
  double out = fallback;
  return isNumber(resolve(v), out) ? out : fallback;
}

namespace {

bool truthyValue(const DeviceValue& value) {
  bool flag = false;
  if (value.to(flag)) return flag;
  double n = 0;
  if (isNumber(value, n)) return n != 0;
  return !value.isNull() && !value.toText().empty();
}

}  // namespace

// A condition: a value, or {"$state": path} with one of eq, neq, gt, gte, lt, lte, and not.
bool Screen::truthy(JsonVariantConst v) const {
  if (!v.is<JsonObjectConst>()) return truthyValue(resolve(v));
  JsonObjectConst c = v.as<JsonObjectConst>();
  const char* path = c["$state"] | c["$bind"] | static_cast<const char*>(nullptr);
  if (!path) return true;
  DeviceValue value;
  lookup(path, value);
  auto compare = [&](JsonVariantConst rhs) -> int {
    const DeviceValue other = resolve(rhs);
    double a = 0;
    double b = 0;
    if (isNumber(value, a) && isNumber(other, b)) return a < b ? -1 : (a > b ? 1 : 0);
    const std::string l = value.toText();
    const std::string r = other.toText();
    return l < r ? -1 : (l > r ? 1 : 0);
  };
  bool result;
  if (!c["eq"].isNull()) {
    result = compare(c["eq"]) == 0;
  } else if (!c["neq"].isNull()) {
    result = compare(c["neq"]) != 0;
  } else if (!c["gt"].isNull()) {
    result = compare(c["gt"]) > 0;
  } else if (!c["gte"].isNull()) {
    result = compare(c["gte"]) >= 0;
  } else if (!c["lt"].isNull()) {
    result = compare(c["lt"]) < 0;
  } else if (!c["lte"].isNull()) {
    result = compare(c["lte"]) <= 0;
  } else {
    result = truthyValue(value);
  }
  return (c["not"] | false) ? !result : result;
}

// ---- Input ----

bool Screen::interactive(int16_t i) const {
  const Node& n = nodes_[i];
  if (n.props["disabled"] | false) return false;
  switch (n.kind) {
    case Kind::Button:
    case Kind::Toggle:
    case Kind::Slider:
    case Kind::Stepper:
    case Kind::Segmented:
      return true;
    default:
      return !n.el["on"]["press"].isNull() || !n.el["on"]["long_press"].isNull();
  }
}

int16_t Screen::hit(int16_t i, int16_t x, int16_t y) const {
  const Node& n = nodes_[i];
  if (!n.visible || !n.box.contains(x, y)) return -1;
  for (size_t c = n.children.size(); c-- > 0;) {
    const int16_t h = hit(n.children[c], x, y);
    if (h >= 0) return h;
  }
  return interactive(i) ? i : -1;
}

void Screen::touch(int16_t x, int16_t y, bool down, uint32_t nowMs) {
  if (nodes_.empty()) layoutNow(nowMs);
  if (down) {
    lastTouchX_ = x;
    lastTouchY_ = y;
  } else {
    // A panel reports no position on release; the finger left where it last was.
    x = lastTouchX_;
    y = lastTouchY_;
  }
  if (down && !touchDown_) {
    touchDown_ = true;
    const int16_t i = nodes_.empty() ? -1 : hit(0, x, y);
    if (i >= 0) press(i, x, y, nowMs);
  } else if (down && touchDown_) {
    drag(x, y);
  } else if (!down && touchDown_) {
    touchDown_ = false;
    release(x, y, nowMs);
  }
}

void Screen::press(int16_t i, int16_t x, int16_t y, uint32_t nowMs) {
  pressed_ = i;
  pressedKey_ = nodes_[i].key;
  pressedAtMs_ = nowMs;
  longFired_ = false;
  focus_ = -1;
  focusKey_.clear();
  if (nodes_[i].kind == Kind::Slider) {
    dragging_ = true;
    drag(x, y);
  }
}

void Screen::drag(int16_t x, int16_t y) {
  (void)y;
  if (pressed_ < 0 || !dragging_) return;
  const Node& n = nodes_[pressed_];
  const double lo = number(n.props["min"], 0);
  const double hi = number(n.props["max"], 100);
  const double step = number(n.props["step"], 1);
  const Rect track = sliderTrack(pressed_);
  double t = track.w > 0 ? static_cast<double>(x - track.x) / track.w : 0;
  t = std::max(0.0, std::min(1.0, t));
  double v = lo + t * (hi - lo);
  if (step > 0) v = lo + std::round((v - lo) / step) * step;
  dragValue_ = std::max(lo, std::min(hi, v));
}

void Screen::release(int16_t x, int16_t y, uint32_t nowMs) {
  (void)nowMs;
  const int16_t i = pressed_;
  const bool wasDragging = dragging_;
  pressed_ = -1;
  pressedKey_.clear();
  dragging_ = false;
  if (i < 0 || longFired_) return;
  if (wasDragging) {
    changeValue(i, DeviceValue(dragValue_));
    return;
  }
  if (!nodes_[i].box.contains(x, y)) return;
  activate(i, x, y);
}

void Screen::activate(int16_t i, int16_t x, int16_t y) {
  const Node& n = nodes_[i];
  switch (n.kind) {
    case Kind::Toggle:
      changeValue(i, DeviceValue(!truthy(n.props["value"])));
      break;
    case Kind::Slider:
      break;
    case Kind::Stepper: {
      const double step = number(n.props["step"], 1);
      const double lo = number(n.props["min"], -1e9);
      const double hi = number(n.props["max"], 1e9);
      const bool up = x >= n.box.x + n.box.w / 2;
      const double v = std::max(lo, std::min(hi, number(n.props["value"], 0) + (up ? step : -step)));
      changeValue(i, DeviceValue(v));
      break;
    }
    case Kind::Segmented: {
      JsonArrayConst options = n.props["options"];
      if (options.size() == 0) break;
      size_t idx = 0;
      if (x >= 0 && n.box.w > 0) {
        idx = static_cast<size_t>(std::max(0, x - n.box.x)) * options.size() / n.box.w;
      } else {
        const std::string current = text(n.props["value"]);
        for (size_t k = 0; k < options.size(); ++k) {
          if (optionValue(options[k]) == current) idx = (k + 1) % options.size();
        }
      }
      idx = std::min(idx, options.size() - 1);
      changeValue(i, DeviceValue(optionValue(options[idx])));
      break;
    }
    default:
      fire(i, "press", DeviceValue());
      break;
  }
  (void)y;
}

std::string Screen::optionValue(JsonVariantConst option) const {
  if (option.is<JsonObjectConst>()) return text(option["value"]);
  return text(option);
}

void Screen::changeValue(int16_t i, const DeviceValue& value) {
  JsonVariantConst bound = nodes_[i].props["value"];
  const char* path = bound["$bind"] | static_cast<const char*>(nullptr);
  const std::string key = nodes_[i].key;
  if (path) write(path, value);
  const int16_t j = find(key) >= 0 && !dirtySpec_ ? find(key) : i;
  fire(j, "change", value);
}

std::vector<int16_t> Screen::focusable() const {
  std::vector<int16_t> out;
  for (size_t i = 0; i < nodes_.size(); ++i) {
    bool shown = true;
    for (int16_t p = static_cast<int16_t>(i); p >= 0; p = nodes_[p].parent) {
      if (!nodes_[p].visible) {
        shown = false;
        break;
      }
    }
    if (shown && interactive(static_cast<int16_t>(i))) out.push_back(static_cast<int16_t>(i));
  }
  return out;
}

void Screen::key(Key k) {
  if (nodes_.empty()) return;
  const std::vector<int16_t> list = focusable();
  if (list.empty()) {
    if (k == Key::Back) fire(0, "back", DeviceValue());
    return;
  }
  size_t at = 0;
  bool has = false;
  for (size_t i = 0; i < list.size(); ++i) {
    if (list[i] == focus_) {
      at = i;
      has = true;
    }
  }
  const Node* n = has ? &nodes_[focus_] : nullptr;
  if (editing_ && n && (k == Key::Next || k == Key::Previous)) {
    const double step = number(n->props["step"], 1);
    const double lo = number(n->props["min"], n->kind == Kind::Slider ? 0 : -1e9);
    const double hi = number(n->props["max"], n->kind == Kind::Slider ? 100 : 1e9);
    const double v = number(n->props["value"], lo) + (k == Key::Next ? step : -step);
    changeValue(focus_, DeviceValue(std::max(lo, std::min(hi, v))));
    return;
  }
  switch (k) {
    case Key::Next:
    case Key::Previous: {
      size_t next = 0;
      if (has) {
        next = k == Key::Next ? (at + 1) % list.size() : (at + list.size() - 1) % list.size();
      } else if (k == Key::Previous) {
        next = list.size() - 1;
      }
      focus_ = list[next];
      focusKey_ = nodes_[focus_].key;
      break;
    }
    case Key::Select:
      if (!has) {
        focus_ = list[0];
        focusKey_ = nodes_[focus_].key;
        break;
      }
      if (n->kind == Kind::Slider || n->kind == Kind::Stepper) {
        editing_ = !editing_;
      } else {
        activate(focus_, -1, -1);
      }
      break;
    case Key::Back:
      if (editing_) {
        editing_ = false;
      } else {
        fire(has ? focus_ : 0, "back", DeviceValue());
      }
      break;
  }
}

void Screen::fire(int16_t i, const char* event, const DeviceValue& value) {
  UiEvent ev;
  ev.display = id_;
  ev.element = nodes_[i].key;
  ev.event = event;
  ev.value = value;
  if (nodes_[i].region >= 0) ev.region = nodes_[i].region == i ? "" : nodes_[nodes_[i].region].key;
  if (nodes_[i].kind == Kind::Generative) ev.region = nodes_[i].key;
  if (onEvent_) onEvent_(ev);

  // Actions can change the spec, which moves every node, so they run from a copy.
  JsonDocument handlers;
  handlers.set(nodes_[i].el["on"][event]);
  bool emit = !ev.region.empty();
  std::vector<JsonObjectConst> list;
  if (handlers.is<JsonArrayConst>()) {
    for (JsonObjectConst a : handlers.as<JsonArrayConst>()) list.push_back(a);
  } else if (handlers.is<JsonObjectConst>()) {
    list.push_back(handlers.as<JsonObjectConst>());
  }
  for (JsonObjectConst a : list) {
    if (strcmp(a["action"] | "", "emit") == 0) {
      emit = true;
      if (a["name"].is<const char*>()) ev.event = a["name"].as<const char*>();
      continue;
    }
    runAction(a, ev);
  }
  if (!emit) return;

  JsonDocument frame;
  frame["type"] = "ui.event";
  frame["display"] = id_;
  frame["element"] = ev.element;
  frame["event"] = ev.event;
  setJson(frame["value"], ev.value);
  if (!ev.region.empty()) frame["region"] = ev.region;
  frame["revision"] = revision_;
  if (send(frame) && !ev.region.empty()) {
    awaiting_ = ev.region;
    awaitingMs_ = nowMs_;
  }
}

void Screen::runAction(JsonObjectConst a, const UiEvent& ev) {
  const std::string kind = a["action"] | "";
  auto valueOf = [&](JsonVariantConst v) -> DeviceValue {
    if (v.is<const char*>() && strcmp(v.as<const char*>(), "$value") == 0) return ev.value;
    return resolve(v);
  };
  if (kind == "set") {
    write(a["path"] | "", valueOf(a["value"]));
  } else if (kind == "toggle") {
    const std::string path = a["path"] | "";
    DeviceValue current;
    lookup(path, current);
    bool on = false;
    current.to(on);
    write(path, DeviceValue(!on));
  } else if (kind == "call") {
    std::string error;
    if (host_ && !host_->callFunction(a["function"] | "", valueOf(a["arg"]).toText(), &error)) {
      error_ = error;
    }
  } else if (kind == "publish") {
    JsonVariantConst data = a["data"];
    const std::string payload = data.is<JsonObjectConst>() && data["$state"].isNull() &&
                                        data["$bind"].isNull()
                                    ? toJson(data)
                                    : valueOf(data).toText();
    if (host_) host_->publish(a["event"] | "", payload);
  } else {
    auto it = actions_.find(kind);
    if (it != actions_.end()) it->second(ev);
  }
}

// ---- Cloud ----

bool Screen::send(JsonDocument& frame) {
  if (!host_ || !host_->online()) return false;
  return host_->sendFrame(toJson(frame.as<JsonVariantConst>()));
}

std::string Screen::spec() const { return toJson(doc_.as<JsonVariantConst>()); }

std::string Screen::helloFrame() const {
  JsonDocument f;
  f["type"] = "ui.hello";
  JsonObject d = f["display"].to<JsonObject>();
  d["id"] = id_;
  d["width"] = info_.width;
  d["height"] = info_.height;
  d["depth"] = info_.depth;
  d["touch"] = info_.touch;
  d["keys"] = info_.keys;
  d["kind"] = info_.kind;
  f["revision"] = revision_;
  f["spec"] = doc_.as<JsonVariantConst>();
  return toJson(f.as<JsonVariantConst>());
}

void Screen::ack(JsonObjectConst frame, const std::string& error) {
  JsonDocument f;
  f["type"] = "ui.ack";
  f["display"] = id_;
  if (frame["request_id"].is<const char*>()) f["request_id"] = frame["request_id"];
  f["revision"] = revision_;
  if (!error.empty()) f["error"] = error;
  send(f);
}

bool Screen::handleFrame(JsonObjectConst frame) {
  const char* display = frame["display"] | "main";
  if (id_ != display) return false;
  const std::string type = frame["type"] | "";
  std::string error;

  if (type == "ui.render" || type == "ui.reset") {
    JsonDocument next;
    if (type == "ui.render") {
      next.set(frame["spec"]);
    } else if (parseJson(next, local_.c_str())) {
      error = "no local spec";
    }
    if (error.empty() && replaceSpec(next, &error)) {
      revision_ = frame["revision"] | 0;
      awaiting_.clear();
    }
    ack(frame, error);
  } else if (type == "ui.patch") {
    const uint32_t rev = frame["revision"] | 0;
    if (rev != revision_ + 1) {
      error = "stale revision: the device is at " + std::to_string(revision_);
    } else {
      JsonDocument next = doc_;
      if (applyPatch(next, frame["ops"], error) && replaceSpec(next, &error)) {
        revision_ = rev;
        awaiting_.clear();
      }
    }
    ack(frame, error);
  } else if (type == "ui.view") {
    const std::string name = frame["name"] | "";
    JsonObjectConst view = frame["spec"];
    viewsRequested_.erase(std::remove(viewsRequested_.begin(), viewsRequested_.end(), name),
                          viewsRequested_.end());
    if (view["elements"].is<JsonObjectConst>() && view["root"].is<const char*>()) {
      views_[name].set(view);
      dirtySpec_ = true;
    }
  } else if (type == "ui.asset") {
    receiveAsset(frame);
  }
  return true;
}

void Screen::connected() {
  viewsRequested_.clear();
  imagesRequested_.clear();
  asset_ = AssetLoad();
  dirtySpec_ = true;
}

void Screen::requestViews() {
  for (const Node& n : nodes_) {
    if (n.kind != Kind::Slot) continue;
    const std::string name = n.props["name"] | "";
    if (name.empty() || views_.count(name) ||
        std::find(viewsRequested_.begin(), viewsRequested_.end(), name) != viewsRequested_.end()) {
      continue;
    }
    JsonDocument f;
    f["type"] = "ui.view.get";
    f["display"] = id_;
    f["name"] = name;
    if (send(f)) viewsRequested_.push_back(name);
  }
}

Screen::Image* Screen::image(const std::string& key) {
  auto it = images_.find(key);
  if (it == images_.end()) return nullptr;
  it->second.usedMs = nowMs_;
  return &it->second;
}

void Screen::requestImage(int16_t i) {
  const Node& n = nodes_[i];
  const std::string src = n.props["src"] | "";
  if (src.empty() || n.box.empty()) return;
  const std::string key = src + "@" + std::to_string(n.box.w) + "x" + std::to_string(n.box.h);
  if (images_.count(key) || !asset_.key.empty() ||
      std::find(imagesRequested_.begin(), imagesRequested_.end(), key) != imagesRequested_.end()) {
    return;
  }
  JsonDocument f;
  f["type"] = "ui.asset.get";
  f["display"] = id_;
  f["name"] = src;
  f["width"] = n.box.w;
  f["height"] = n.box.h;
  f["format"] = theme_.mono ? "mono" : "rgb565";
  f["fit"] = n.props["fit"] | "contain";
  const Color bg = theme_.bg;
  char hex[8];
  snprintf(hex, sizeof(hex), "#%02x%02x%02x", ((bg >> 11) & 0x1f) * 255 / 31,
           ((bg >> 5) & 0x3f) * 255 / 63, (bg & 0x1f) * 255 / 31);
  f["background"] = hex;
  if (send(f)) {
    imagesRequested_.push_back(key);
    asset_ = AssetLoad();
    asset_.key = key;
    asset_.startedMs = nowMs_;
  }
}

void Screen::receiveAsset(JsonObjectConst frame) {
  const std::string key = std::string(frame["name"] | "") + "@" +
                          std::to_string(frame["width"] | 0) + "x" +
                          std::to_string(frame["height"] | 0);
  if (key != asset_.key) return;
  if (!frame["error"].isNull()) {
    images_[key] = Image();  // remembered as missing so it is not asked for again
    asset_ = AssetLoad();
    fullRepaint_ = true;
    return;
  }
  const uint32_t total = frame["total"] | 0;
  const uint32_t offset = frame["offset"] | 0;
  // A lost or bad chunk drops the transfer and lets the next layout ask for the image again.
  auto restart = [&] {
    imagesRequested_.erase(std::remove(imagesRequested_.begin(), imagesRequested_.end(), key),
                           imagesRequested_.end());
    asset_ = AssetLoad();
    dirtySpec_ = true;
  };
  if (total == 0 || total > ATOM_UI_IMAGE_CACHE || offset != asset_.data.size()) {
    restart();
    return;
  }
  std::string bytes;
  if (!base64Decode(frame["data"] | "", bytes)) {
    restart();
    return;
  }
  if (asset_.data.empty()) asset_.data.reserve(total);
  asset_.data.insert(asset_.data.end(), bytes.begin(), bytes.end());
  if (asset_.data.size() < total) return;

  Image img;
  img.w = frame["width"] | 0;
  img.h = frame["height"] | 0;
  img.mono = strcmp(frame["format"] | "", "mono") == 0;
  // Drawing indexes the pixels by width and height, so they must account for every byte.
  const size_t expected = img.mono ? static_cast<size_t>((img.w + 7) / 8) * img.h
                                   : static_cast<size_t>(img.w) * img.h * 2;
  if (asset_.data.size() != expected) img = Image();  // remembered as missing
  else img.data = std::move(asset_.data);
  img.usedMs = nowMs_;
  images_[key] = std::move(img);
  asset_ = AssetLoad();
  trimImages();
  fullRepaint_ = true;
}

void Screen::trimImages() {
  size_t total = 0;
  for (const auto& kv : images_) total += kv.second.data.size();
  while (total > ATOM_UI_IMAGE_CACHE && images_.size() > 1) {
    auto oldest = images_.begin();
    for (auto it = images_.begin(); it != images_.end(); ++it) {
      if (it->second.usedMs < oldest->second.usedMs) oldest = it;
    }
    total -= oldest->second.data.size();
    images_.erase(oldest);
  }
}

// ---- Loop ----

void Screen::loop(uint32_t nowMs) {
  if (!begun_) return;
  nowMs_ = nowMs;
  if (info_.touch) {
    // Only the panel's own touch is polled here; a touch fed in through touch() ends there too.
    int16_t x = lastTouchX_;
    int16_t y = lastTouchY_;
    const bool down = display_.readTouch(x, y);
    if (down || (touchDown_ && panelTouch_)) {
      panelTouch_ = true;
      touch(x, y, down, nowMs);
      panelTouch_ = down;
    }
  }
  if (pressed_ >= 0 && !longFired_ && !dragging_ && nowMs - pressedAtMs_ >= kLongPressMs &&
      !nodes_[pressed_].el["on"]["long_press"].isNull()) {
    longFired_ = true;
    fire(pressed_, "long_press", DeviceValue());
  }
  if (!awaiting_.empty() && nowMs - awaitingMs_ >= kAwaitTimeoutMs) awaiting_.clear();
  if (!asset_.key.empty() && nowMs - asset_.startedMs >= kAssetTimeoutMs) asset_ = AssetLoad();

  // A frame when something changed, and every 100 ms to pick up new variable values; animations
  // run at about 15 frames a second.
  const uint32_t since = nowMs - lastFrameMs_;
  bool due = dirtySpec_ || fullRepaint_ || since >= 100;
  if (!due && since >= 66) {
    for (size_t i = 0; i < nodes_.size() && !due; ++i) due = animated(static_cast<int16_t>(i));
  }
  if (!due && (touchDown_ || pressed_ >= 0) && since >= 33) due = true;
  if (!due) return;
  lastFrameMs_ = nowMs;
  animFrame_ = nowMs / 66;
  layoutNow(nowMs);
  paintAll();
}

}  // namespace ui
}  // namespace atom
