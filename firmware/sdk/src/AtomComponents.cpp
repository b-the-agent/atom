#include "AtomComponents.h"

#include <algorithm>
#include <cctype>
#include <cstdio>
#include <cstdlib>
#include <utility>

namespace atom {

namespace {

std::vector<std::string> words(const std::string& text) {
  std::vector<std::string> out;
  std::string word;
  for (char c : text) {
    if (std::isspace(static_cast<unsigned char>(c)) || c == ',') {
      if (!word.empty()) out.push_back(word);
      word.clear();
    } else {
      word.push_back(static_cast<char>(std::tolower(static_cast<unsigned char>(c))));
    }
  }
  if (!word.empty()) out.push_back(word);
  return out;
}

// "40", "40%" or "40.0" as a whole percent.
bool parsePercent(std::string word, int& out) {
  if (!word.empty() && word.back() == '%') word.pop_back();
  return DeviceValue(word).to(out);
}

bool isFiller(const std::string& word) {
  return word == "brightness" || word == "speed" || word == "level" || word == "color" ||
         word == "target" || word == "to";
}

}  // namespace

bool parseColor(const std::string& text, uint32_t& out) {
  std::string s;
  for (char c : text) {
    if (!std::isspace(static_cast<unsigned char>(c))) {
      s.push_back(static_cast<char>(std::tolower(static_cast<unsigned char>(c))));
    }
  }
  struct Named {
    const char* name;
    uint32_t color;
  };
  static const Named kNames[] = {
      {"white", Color::White},   {"warm", Color::WarmWhite},  {"red", Color::Red},
      {"orange", Color::Orange}, {"yellow", Color::Yellow},   {"green", Color::Green},
      {"cyan", Color::Cyan},     {"blue", Color::Blue},       {"magenta", Color::Magenta},
      {"purple", 0x800080u},     {"pink", 0xff69b4u},         {"black", Color::Black},
  };
  for (const Named& named : kNames) {
    if (s == named.name) {
      out = named.color;
      return true;
    }
  }
  if (s.rfind("#", 0) == 0) {
    s.erase(0, 1);
  } else if (s.rfind("0x", 0) == 0) {
    s.erase(0, 2);
  }
  const auto isHex = [](char c) { return std::isxdigit(static_cast<unsigned char>(c)) != 0; };
  if (s.size() != 6 || !std::all_of(s.begin(), s.end(), isHex)) return false;
  out = static_cast<uint32_t>(std::strtoul(s.c_str(), nullptr, 16));
  return true;
}

std::string formatColor(uint32_t color) {
  char buf[8];
  std::snprintf(buf, sizeof(buf), "#%06x", static_cast<unsigned>(color & 0xffffffu));
  return buf;
}

uint32_t dimColor(uint32_t color, int percent) {
  percent = std::max(0, std::min(100, percent));
  const auto channel = [&](int shift) {
    return ((((color >> shift) & 0xffu) * static_cast<uint32_t>(percent) + 50) / 100) << shift;
  };
  return channel(16) | channel(8) | channel(0);
}

bool ColorState::assign(const DeviceValue& v, std::string* error) {
  uint32_t color = 0;
  if ((v.type == ValueType::String && parseColor(v.stringVal, color)) ||
      (v.type == ValueType::Int && v.to(color) && color <= 0xffffffu)) {
    set(color);
    return true;
  }
  if (error) *error = "expected a color such as #ff8800 or red, got '" + v.toText() + "'";
  return false;
}

// Switch

Switch::Switch(const char* name, bool initial) : Component(name), power(name, initial) {}

Switch& Switch::onChange(std::function<void(bool)> listener) {
  power.onChange([listener](const bool& on) { listener(on); });
  return *this;
}

Switch& Switch::follow(const char* event, const char* field) {
  power.follow(event, field);
  return *this;
}

Switch& Switch::publish(const char* event, const char* field) {
  power.publish(event, field);
  return *this;
}

Switch& Switch::persistent(bool on) {
  power.persistent(on);
  return *this;
}

void Switch::attach(ComponentHost& host) {
  host.expose(power);
  host.command(name_, [this](const std::string& arg) -> FunctionResult {
    const std::vector<std::string> args = words(arg);
    bool on = false;
    if (args.empty() || (args.size() == 1 && args[0] == "toggle")) {
      toggle();
    } else if (args.size() == 1 && DeviceValue(args[0]).to(on)) {
      set(on);
    } else {
      return FunctionResult::fail(name_ + ": expected on, off or toggle, got '" + arg + "'");
    }
    return isOn() ? 1 : 0;
  });
}

// Dimmable, Light and Fan

Dimmable::Dimmable(const char* name, const char* levelName, bool initial)
    : Component(name), power(name, initial), level(name_ + "." + levelName, 100) {
  level.range(0, 100);
  power.onChange([this](const bool&) { updated(); });
  level.onChange([this](const int&) { updated(); });
}

void Dimmable::updated() {
  for (size_t i = 0; i < updateListeners_.size(); ++i) updateListeners_[i]();
}

Dimmable& Dimmable::onChange(std::function<void(bool)> listener) {
  power.onChange([listener](const bool& on) { listener(on); });
  return *this;
}

Dimmable& Dimmable::onUpdate(std::function<void()> listener) {
  updateListeners_.push_back(std::move(listener));
  return *this;
}

Dimmable& Dimmable::bind(Output& output) {
  output.write(this->output());
  return onUpdate([this, &output]() { output.write(this->output()); });
}

Dimmable& Dimmable::follow(const char* event, const char* field) {
  power.follow(event, field);
  return *this;
}

Dimmable& Dimmable::publish(const char* event, const char* field) {
  power.publish(event, field);
  return *this;
}

Dimmable& Dimmable::persistent(bool on) {
  power.persistent(on);
  level.persistent(on);
  return *this;
}

bool Dimmable::command(const std::string& word, std::string& error) {
  error = "unknown '" + word + "': try on, off, toggle or 40%";
  return false;
}

void Dimmable::attach(ComponentHost& host) {
  host.expose(power);
  host.expose(level);
  host.command(name_, [this](const std::string& arg) -> FunctionResult {
    const std::vector<std::string> args = words(arg);
    if (args.empty()) toggle();
    for (const std::string& word : args) {
      bool on = false;
      int percent = 0;
      std::string error;
      // The component's own words go first, so a fan's "low" is a speed, not off.
      if (isFiller(word) || command(word, error)) continue;
      if (word == "toggle") {
        toggle();
      } else if (DeviceValue(word).to(on)) {
        set(on);
      } else if (parsePercent(word, percent)) {
        // A level above 0 turns it on; 0 turns it off and keeps the last level for next time.
        if (percent > 0) {
          level = percent;
          on = true;
        }
        set(on);
      } else {
        return FunctionResult::fail(name_ + ": " + error);
      }
    }
    return isOn() ? level.get() : 0;
  });
}

Light::Light(const char* name, bool initial)
    : Dimmable(name, "brightness", initial), brightness(level), color(name_ + ".color", Color::White) {
  color.onChange([this](const uint32_t&) { updated(); });
}

Light& Light::bind(LEDStatus& status) {
  const auto show = [this, &status]() {
    status.color(power ? dimColor(color, level) : color.get());
    status.set(isOn());
  };
  show();
  if (!status.isActive()) status.activate();
  onUpdate(show);
  return *this;
}

Light& Light::bind(Output& red, Output& green, Output& blue) {
  const auto show = [this, &red, &green, &blue]() {
    const uint32_t c = shownColor();
    red.write(((c >> 16) & 0xff) / 255.0f);
    green.write(((c >> 8) & 0xff) / 255.0f);
    blue.write((c & 0xff) / 255.0f);
  };
  show();
  onUpdate(show);
  return *this;
}

Light& Light::persistent(bool on) {
  Dimmable::persistent(on);
  color.persistent(on);
  return *this;
}

void Light::attach(ComponentHost& host) {
  Dimmable::attach(host);
  host.expose(color);
}

bool Light::command(const std::string& word, std::string& error) {
  uint32_t c = 0;
  if (parseColor(word, c)) {
    color = c;
    on();
    return true;
  }
  error = "unknown '" + word + "': try on, off, toggle, 40%, #ff8800 or red";
  return false;
}

Fan::Fan(const char* name, bool initial) : Dimmable(name, "speed", initial), speed(level) {}

bool Fan::command(const std::string& word, std::string& error) {
  const int preset = word == "low" ? 33 : word == "medium" ? 66 : word == "high" ? 100 : 0;
  if (preset > 0) {
    speed = preset;
    on();
    return true;
  }
  error = "unknown '" + word + "': try on, off, toggle, 40%, low, medium or high";
  return false;
}

// Thermostat

Thermostat::Thermostat(const char* name, float targetTemperature)
    : Component(name),
      temperature(name_ + ".temperature", std::numeric_limits<float>::quiet_NaN()),
      target(name_ + ".target", targetTemperature),
      mode(name_ + ".mode", "heat"),
      action(name, "idle") {
  mode.accept([](const std::string& m) {
    return m == "off" || m == "heat" || m == "cool" || m == "auto";
  });
  temperature.onChange([this](const float&) { control(); });
  target.onChange([this](const float&) { control(); });
  mode.onChange([this](const std::string&) { control(); });
}

Thermostat& Thermostat::hysteresis(float band) {
  band_ = band;
  control();
  return *this;
}

Thermostat& Thermostat::persistent(bool on) {
  target.persistent(on);
  mode.persistent(on);
  return *this;
}

void Thermostat::control() {
  const std::string& m = mode.get();
  const float t = temperature;
  if (m == "off" || std::isnan(t)) {
    heating = false;
    cooling = false;
    action = m == "off" ? "off" : "idle";
    return;
  }
  const bool canHeat = m == "heat" || m == "auto";
  const bool canCool = m == "cool" || m == "auto";
  // Heat from below the band up to the target, cool from above it down to the target.
  if (!canHeat || t >= target) {
    heating = false;
  } else if (t <= target - band_ / 2) {
    heating = true;
  }
  if (!canCool || t <= target) {
    cooling = false;
  } else if (t >= target + band_ / 2) {
    cooling = true;
  }
  action = heating ? "heating" : cooling ? "cooling" : "idle";
}

void Thermostat::attach(ComponentHost& host) {
  host.expose(action);
  host.expose(temperature);
  host.expose(target);
  host.expose(mode);
  host.command(name_, [this](const std::string& arg) -> FunctionResult {
    const std::vector<std::string> args = words(arg);
    if (args.empty()) return FunctionResult::fail(name_ + ": expected heat, cool, auto, off or a target");
    for (const std::string& word : args) {
      float t = 0;
      if (mode.set(word)) continue;
      if (DeviceValue(word).to(t)) {
        target = t;
      } else if (!isFiller(word)) {
        return FunctionResult::fail(
            name_ + ": unknown '" + word + "': try heat, cool, auto, off or a target such as 21.5");
      }
    }
    return static_cast<int>(std::lround(target.get()));
  });
}

// Cover

Cover::Cover(const char* name)
    : Component(name), position(name, 0), motion(name_ + ".motion", "stopped") {
  position.range(0, 100);
  position.onChange([this](const int& p) {
    if (travelMs_ == 0 || direction_ == 0) estimate_ = static_cast<float>(p);
    if ((direction_ > 0 && p >= target_) || (direction_ < 0 && p <= target_)) stop();
  });
}

void Cover::stop() {
  target_ = position;
  drive(0);
}

void Cover::moveTo(int percent) {
  target_ = std::max(0, std::min(100, percent));
  drive(target_ > position ? 1 : target_ < position ? -1 : 0);
}

void Cover::drive(int direction) {
  if (direction == direction_) return;
  direction_ = direction;
  motion = direction > 0 ? "opening" : direction < 0 ? "closing" : "stopped";
  for (size_t i = 0; i < moveHandlers_.size(); ++i) moveHandlers_[i](direction);
}

Cover& Cover::onMove(std::function<void(int direction)> handler) {
  moveHandlers_.push_back(std::move(handler));
  return *this;
}

Cover& Cover::bind(Output& opening, Output& closing) {
  opening.set(direction_ > 0);
  closing.set(direction_ < 0);
  return onMove([&opening, &closing](int direction) {
    // Release one side before engaging the other, so both are never on together.
    if (direction <= 0) opening.set(false);
    if (direction >= 0) closing.set(false);
    if (direction > 0) opening.set(true);
    if (direction < 0) closing.set(true);
  });
}

Cover& Cover::travelTime(uint32_t ms) {
  travelMs_ = ms;
  return *this;
}

void Cover::loop(uint32_t nowMs) {
  // The first pass only starts the clock, so a move begun in setup() does not count boot time.
  const uint32_t elapsed = ticked_ ? nowMs - lastMs_ : 0;
  ticked_ = true;
  lastMs_ = nowMs;
  if (direction_ == 0 || travelMs_ == 0) return;
  estimate_ += direction_ * 100.0f * static_cast<float>(elapsed) / static_cast<float>(travelMs_);
  if ((direction_ > 0 && estimate_ >= target_) || (direction_ < 0 && estimate_ <= target_)) {
    estimate_ = static_cast<float>(target_);
  }
  position = static_cast<int>(std::lround(estimate_));
}

void Cover::attach(ComponentHost& host) {
  host.expose(position);
  host.expose(motion);
  host.command(name_, [this](const std::string& arg) -> FunctionResult {
    const std::vector<std::string> args = words(arg);
    int percent = 0;
    if (args.size() != 1) return FunctionResult::fail(name_ + ": expected open, close, stop or a position");
    const std::string& word = args[0];
    if (word == "open" || word == "up") {
      open();
    } else if (word == "close" || word == "down") {
      close();
    } else if (word == "stop") {
      stop();
    } else if (parsePercent(word, percent) && percent >= 0 && percent <= 100) {
      moveTo(percent);
    } else {
      return FunctionResult::fail(name_ + ": unknown '" + word + "': try open, close, stop or 0-100");
    }
    return target_;
  });
}

// What each component tells Atom about itself.

void Switch::describe(ComponentInfo& info) const {
  info.type = "switch";
  info.function = name_;
  info.state("power", power.key());
}

void Dimmable::describe(ComponentInfo& info) const {
  info.function = name_;
  info.state("power", power.key()).state("level", level.key());
  info.attr("min", 0).attr("max", 100).attr("unit", "%");
}

void Light::describe(ComponentInfo& info) const {
  Dimmable::describe(info);
  info.type = "light";
  info.states[1].first = "brightness";
  info.state("color", color.key());
}

void Fan::describe(ComponentInfo& info) const {
  Dimmable::describe(info);
  info.type = "fan";
  info.states[1].first = "speed";
  info.options = {"low", "medium", "high"};
}

void Thermostat::describe(ComponentInfo& info) const {
  info.type = "thermostat";
  info.function = name_;
  info.state("action", action.key())
      .state("temperature", temperature.key())
      .state("target", target.key())
      .state("mode", mode.key());
  info.attr("step", 0.5);
  info.options = {"off", "heat", "cool", "auto"};
}

void Cover::describe(ComponentInfo& info) const {
  info.type = "cover";
  info.function = name_;
  info.state("position", position.key()).state("motion", motion.key());
  info.attr("min", 0).attr("max", 100).attr("unit", "%");
}

void Valve::describe(ComponentInfo& info) const {
  Cover::describe(info);
  info.type = "valve";
}

// ServoMotor

ServoMotor::ServoMotor(const char* name, int minAngle, int maxAngle)
    : Component(name),
      angle(name, std::min(minAngle, maxAngle)),
      min_(std::min(minAngle, maxAngle)),
      max_(std::max(minAngle, maxAngle)),
      target_(min_),
      exact_(static_cast<float>(min_)) {
  angle.range(min_, max_);
  // Set directly (or restored from flash): that is the new target too.
  angle.onChange([this](const int& a) {
    if (std::lround(exact_) != a) {
      target_ = a;
      exact_ = static_cast<float>(a);
    }
  });
}

void ServoMotor::moveTo(int degrees) {
  target_ = std::max(min_, std::min(max_, degrees));
  if (speed_ <= 0) {
    exact_ = static_cast<float>(target_);
    angle = target_;
  }
}

ServoMotor& ServoMotor::bind(Output& output) {
  const float span = static_cast<float>(std::max(1, max_ - min_));
  const int min = min_;
  angle.bind(output, [min, span](int a) { return (a - min) / span; });
  return *this;
}

ServoMotor& ServoMotor::speed(float degreesPerSecond) {
  speed_ = std::max(0.0f, degreesPerSecond);
  return *this;
}

ServoMotor& ServoMotor::persistent(bool on) {
  angle.persistent(on);
  return *this;
}

void ServoMotor::loop(uint32_t nowMs) {
  const uint32_t elapsed = ticked_ ? nowMs - lastMs_ : 0;
  ticked_ = true;
  lastMs_ = nowMs;
  if (speed_ <= 0 || angle == target_) return;
  const float stepDeg = speed_ * static_cast<float>(elapsed) / 1000.0f;
  if (std::fabs(target_ - exact_) <= stepDeg) {
    exact_ = static_cast<float>(target_);
  } else {
    exact_ += target_ > exact_ ? stepDeg : -stepDeg;
  }
  angle = static_cast<int>(std::lround(exact_));
}

void ServoMotor::attach(ComponentHost& host) {
  host.expose(angle);
  host.command(name_, [this](const std::string& arg) -> FunctionResult {
    const std::vector<std::string> args = words(arg);
    int degrees = 0;
    if (args.size() != 1) return FunctionResult::fail(name_ + ": expected an angle, +10, -10, min, max or center");
    const std::string& word = args[0];
    if (word == "min") {
      moveTo(min_);
    } else if (word == "max") {
      moveTo(max_);
    } else if (word == "center" || word == "centre") {
      moveTo((min_ + max_) / 2);
    } else if ((word[0] == '+' || word[0] == '-') && DeviceValue(word.substr(1)).to(degrees)) {
      moveTo(target_ + (word[0] == '+' ? degrees : -degrees));
    } else if (DeviceValue(word).to(degrees) && degrees >= min_ && degrees <= max_) {
      moveTo(degrees);
    } else {
      return FunctionResult::fail(
          name_ + ": expected an angle from " + std::to_string(min_) + " to " + std::to_string(max_) +
          ", +10, -10, min, max or center");
    }
    return target_;
  });
}

void ServoMotor::describe(ComponentInfo& info) const {
  info.type = "servo";
  info.function = name_;
  info.state("angle", angle.key());
  info.attr("min", min_).attr("max", max_).attr("unit", "°");
}

// Buzzer

namespace {

bool buzzerPattern(const std::string& name, std::vector<uint16_t>& steps, bool& repeat) {
  repeat = false;
  if (name == "beep") {
    steps = {100};
  } else if (name == "double") {
    steps = {100, 100, 100};
  } else if (name == "triple") {
    steps = {100, 100, 100, 100, 100};
  } else if (name == "long") {
    steps = {600};
  } else if (name == "chirp") {
    steps = {30};
  } else if (name == "alarm") {
    steps = {300, 300};
    repeat = true;
  } else {
    return false;
  }
  return true;
}

}  // namespace

Buzzer::Buzzer(const char* name, Output& output) : Component(name), sounding(name, false), output_(output) {}

void Buzzer::beeps(int count) {
  std::vector<uint16_t> steps;
  for (int i = 0; i < std::max(1, std::min(count, 20)); ++i) {
    if (i > 0) steps.push_back(100);
    steps.push_back(100);
  }
  play(steps, false);
}

bool Buzzer::play(const std::string& pattern) {
  std::vector<uint16_t> steps;
  bool repeat = false;
  if (!buzzerPattern(pattern, steps, repeat)) return false;
  play(std::move(steps), repeat);
  return true;
}

void Buzzer::play(std::vector<uint16_t> steps, bool repeat) {
  if (steps.empty()) {
    silence();
    return;
  }
  steps_ = std::move(steps);
  repeat_ = repeat;
  step_ = 0;
  started_ = false;
  sounding = true;
}

void Buzzer::silence() {
  steps_.clear();
  output_.off();
  sounding = false;
}

void Buzzer::loop(uint32_t nowMs) {
  if (steps_.empty()) return;
  if (!started_) {
    started_ = true;
    stepStartMs_ = nowMs;
    output_.on();
  }
  while (nowMs - stepStartMs_ >= steps_[step_]) {
    stepStartMs_ += steps_[step_];
    if (++step_ >= steps_.size()) {
      if (!repeat_) {
        silence();
        return;
      }
      step_ = 0;
    }
    output_.set(step_ % 2 == 0);
  }
}

void Buzzer::attach(ComponentHost& host) {
  output_.off();
  host.expose(sounding);
  host.command(name_, [this](const std::string& arg) -> FunctionResult {
    const std::vector<std::string> args = words(arg);
    const std::string word = args.empty() ? "beep" : args[0];
    int count = 0;
    if (args.size() > 1) return FunctionResult::fail(name_ + ": expected one pattern or a number");
    if (word == "off" || word == "stop" || word == "silence") {
      silence();
    } else if (DeviceValue(word).to(count) && count > 0) {
      beeps(count);
    } else if (!play(word)) {
      return FunctionResult::fail(
          name_ + ": unknown '" + word + "': try beep, double, triple, long, chirp, alarm, off or 3");
    }
    return sounding ? 1 : 0;
  });
}

void Buzzer::describe(ComponentInfo& info) const {
  info.type = "buzzer";
  info.function = name_;
  info.state("sounding", sounding.key());
  info.options = {"beep", "double", "triple", "long", "chirp", "alarm", "off"};
}

// LedStrip

namespace {

uint32_t wheel(uint8_t pos) {
  if (pos < 85) return Color::rgb(255 - pos * 3, pos * 3, 0);
  if (pos < 170) {
    pos -= 85;
    return Color::rgb(0, 255 - pos * 3, pos * 3);
  }
  pos -= 170;
  return Color::rgb(pos * 3, 0, 255 - pos * 3);
}

}  // namespace

LedStrip::LedStrip(const char* name, PixelOutput& pixels)
    : Light(name),
      effect(name_ + ".effect", {"solid", "rainbow", "chase", "pulse", "sparkle"}, "solid"),
      pixels_(pixels) {
  onUpdate([this]() { dirty_ = true; });
  effect.onChange([this](const std::string&) { dirty_ = true; });
}

LedStrip& LedStrip::fps(uint8_t framesPerSecond) {
  frameMs_ = 1000 / std::max<uint8_t>(1, framesPerSecond);
  return *this;
}

void LedStrip::attach(ComponentHost& host) {
  Light::attach(host);
  host.expose(effect);
}

bool LedStrip::command(const std::string& word, std::string& error) {
  if (effect.is(word)) {
    effect = word;
    on();
    return true;
  }
  if (Light::command(word, error)) return true;
  error = "unknown '" + word + "': try on, off, 40%, red, or solid, rainbow, chase, pulse, sparkle";
  return false;
}

void LedStrip::loop(uint32_t nowMs) {
  const bool animated = isOn() && effect.get() != "solid";
  if (!dirty_ && (!animated || nowMs - lastFrameMs_ < frameMs_)) return;
  dirty_ = false;
  lastFrameMs_ = nowMs;
  render(nowMs);
}

void LedStrip::render(uint32_t nowMs) {
  const uint16_t n = pixels_.count();
  const std::string& fx = effect.get();
  const int level = isOn() ? brightness.get() : 0;
  for (uint16_t i = 0; i < n; ++i) {
    uint32_t c = 0;
    if (level == 0) {
      c = 0;
    } else if (fx == "rainbow") {
      c = dimColor(wheel(static_cast<uint8_t>(i * 256 / std::max<uint16_t>(1, n) + nowMs / 20)), level);
    } else if (fx == "chase") {
      c = (i + nowMs / 60) % 6 < 2 ? dimColor(color, level) : dimColor(color, level / 10);
    } else if (fx == "pulse") {
      const double wave = 0.5 + 0.5 * std::sin(nowMs * 2 * 3.14159265 / 2000.0);
      c = dimColor(color, static_cast<int>(level * (0.15 + 0.85 * wave)));
    } else if (fx == "sparkle") {
      seed_ = seed_ * 1664525u + 1013904223u;
      c = (seed_ >> 24) < 8 ? dimColor(Color::White, level) : dimColor(color, level * 3 / 10);
    } else {
      c = dimColor(color, level);
    }
    pixels_.setPixel(i, c);
  }
  pixels_.show();
}

void LedStrip::describe(ComponentInfo& info) const {
  Light::describe(info);
  info.state("effect", effect.key());
  info.options = effect.options();
}

}  // namespace atom
