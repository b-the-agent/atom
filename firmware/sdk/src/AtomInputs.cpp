#include "AtomInputs.h"

#include <algorithm>
#include <cmath>

namespace atom {

namespace detail {

Filter smoothing(double alpha) {
  alpha = std::max(0.001, std::min(1.0, alpha));
  auto state = std::make_shared<std::pair<bool, double>>(false, 0.0);
  return [alpha, state](double x) {
    state->second = state->first ? state->second + alpha * (x - state->second) : x;
    state->first = true;
    return state->second;
  };
}

Filter medianOf(size_t window) {
  window = std::max<size_t>(1, window);
  auto recent = std::make_shared<std::vector<double>>();
  return [window, recent](double x) {
    recent->push_back(x);
    if (recent->size() > window) recent->erase(recent->begin());
    std::vector<double> sorted = *recent;
    std::sort(sorted.begin(), sorted.end());
    const size_t n = sorted.size();
    return n % 2 ? sorted[n / 2] : (sorted[n / 2 - 1] + sorted[n / 2]) / 2;
  };
}

Filter linear(double rawA, double valueA, double rawB, double valueB) {
  const double slope = rawB != rawA ? (valueB - valueA) / (rawB - rawA) : 0;
  return [rawA, valueA, slope](double x) { return valueA + (x - rawA) * slope; };
}

}  // namespace detail

// Button

Button::Button(const char* name, uint8_t pin, Polarity polarity)
    : Component(name), hasPin_(true), pin_(pin), activeLow_(polarity == Polarity::ActiveLow) {}

Button::Button(const char* name, std::function<bool()> isPressed)
    : Component(name), isPressed_(std::move(isPressed)) {}

Button& Button::onPress(Handler handler) {
  press_ = std::move(handler);
  return *this;
}

Button& Button::onRelease(Handler handler) {
  release_ = std::move(handler);
  return *this;
}

Button& Button::onClick(Handler handler) {
  click_ = std::move(handler);
  return *this;
}

Button& Button::onDoubleClick(Handler handler) {
  doubleClick_ = std::move(handler);
  return *this;
}

Button& Button::onHold(uint32_t ms, Handler handler) {
  holdMs_ = ms;
  hold_ = std::move(handler);
  return *this;
}

Button& Button::debounce(uint32_t ms) {
  debounceMs_ = ms;
  return *this;
}

Button& Button::doubleClickMs(uint32_t ms) {
  doubleClickMs_ = ms;
  return *this;
}

Button& Button::publish(const char* event) {
  publishEvent_ = event ? event : "";
  return *this;
}

void Button::attach(ComponentHost& host) {
  host_ = &host;
  if (hasPin_) hal::inputMode(pin_, activeLow_);
}

void Button::fire(const Handler& handler, const char* action) {
  if (handler) handler();
  if (action && host_ && !publishEvent_.empty()) {
    host_->emit(publishEvent_, buildJsonObject({{"action", action}}));
  }
}

void Button::loop(uint32_t nowMs) {
  const bool raw = hasPin_ ? hal::readDigital(pin_) != activeLow_ : (isPressed_ && isPressed_());
  if (raw != raw_) {
    raw_ = raw;
    rawChangedMs_ = nowMs;
  }
  if (raw_ != stable_ && nowMs - rawChangedMs_ >= debounceMs_) {
    stable_ = raw_;
    if (stable_) {
      pressedAtMs_ = nowMs;
      held_ = false;
      fire(press_, nullptr);
    } else {
      fire(release_, nullptr);
      if (!held_) {
        if (!doubleClick_) {
          fire(click_, "click");
        } else if (++clicks_ >= 2) {
          clicks_ = 0;
          fire(doubleClick_, "double_click");
        } else {
          clickAtMs_ = nowMs;
        }
      }
    }
  }
  if (stable_ && !held_ && hold_ && nowMs - pressedAtMs_ >= holdMs_) {
    held_ = true;
    clicks_ = 0;
    fire(hold_, "hold");
  }
  if (clicks_ == 1 && !stable_ && nowMs - clickAtMs_ > doubleClickMs_) {
    clicks_ = 0;
    fire(click_, "click");
  }
}

// BinarySensor

BinarySensor::BinarySensor(const char* name, uint8_t pin, Polarity polarity, bool pullUp)
    : Component(name),
      active(name, false),
      hasPin_(true),
      pin_(pin),
      activeLow_(polarity == Polarity::ActiveLow),
      pullUp_(pullUp) {}

BinarySensor::BinarySensor(const char* name, std::function<bool()> isActive)
    : Component(name), active(name, false), read_(std::move(isActive)) {}

BinarySensor& BinarySensor::kind(const char* deviceClass) {
  class_ = deviceClass ? deviceClass : "";
  return *this;
}

BinarySensor& BinarySensor::debounce(uint32_t ms) {
  debounceMs_ = ms;
  return *this;
}

BinarySensor& BinarySensor::onActivate(std::function<void()> fn) {
  active.onChange([fn](const bool& on) {
    if (on) fn();
  });
  return *this;
}

BinarySensor& BinarySensor::onDeactivate(std::function<void()> fn) {
  active.onChange([fn](const bool& on) {
    if (!on) fn();
  });
  return *this;
}

BinarySensor& BinarySensor::publish(const char* event) {
  active.publish(event, "active");
  return *this;
}

void BinarySensor::attach(ComponentHost& host) {
  if (hasPin_) hal::inputMode(pin_, pullUp_);
  host.expose(active);
}

void BinarySensor::loop(uint32_t nowMs) {
  const bool raw = hasPin_ ? hal::readDigital(pin_) != activeLow_ : (read_ && read_());
  // The first reading is taken as is: a door that is open at boot is open, not a change to wait
  // out.
  if (!primed_) {
    primed_ = true;
    raw_ = raw;
    active = raw;
    return;
  }
  if (raw != raw_) {
    raw_ = raw;
    rawChangedMs_ = nowMs;
  }
  if (raw_ != active.get() && nowMs - rawChangedMs_ >= debounceMs_) active = raw_;
}

void BinarySensor::describe(ComponentInfo& info) const {
  info.type = "binary_sensor";
  info.state("active", active.key());
  if (!class_.empty()) info.attr("class", class_);
}

// Battery

Battery::Battery(const char* name)
    : Component(name),
      percent(name, std::numeric_limits<float>::quiet_NaN()),
      voltage(name_ + ".voltage", std::numeric_limits<float>::quiet_NaN()),
      low(name_ + ".low", false),
      charging(name_ + ".charging", false),
      curve_({{3.00f, 0}, {3.30f, 5}, {3.60f, 20}, {3.70f, 40}, {3.80f, 60},
              {3.90f, 75}, {4.00f, 85}, {4.10f, 95}, {4.20f, 100}}) {
  percent.range(0, 100);
  voltage.minChange(0.01);
}

Battery& Battery::read(std::function<float()> volts) {
  readVolts_ = std::move(volts);
  return *this;
}

Battery& Battery::readCharging(std::function<bool()> isCharging) {
  readCharging_ = std::move(isCharging);
  return *this;
}

Battery& Battery::every(uint32_t intervalMs) {
  intervalMs_ = intervalMs;
  return *this;
}

Battery& Battery::curve(Curve points) {
  std::sort(points.begin(), points.end());
  if (!points.empty()) curve_ = std::move(points);
  return *this;
}

Battery& Battery::cells(int count) {
  cells_ = std::max(1, count);
  return *this;
}

Battery& Battery::lowAt(int pct) {
  lowAt_ = pct;
  return *this;
}

Battery& Battery::smooth(double alpha) {
  smooth_ = detail::smoothing(alpha);
  return *this;
}

int Battery::percentFor(float volts) const {
  const float v = volts / static_cast<float>(cells_);
  if (v <= curve_.front().first) return curve_.front().second;
  if (v >= curve_.back().first) return curve_.back().second;
  for (size_t i = 1; i < curve_.size(); ++i) {
    if (v <= curve_[i].first) {
      const auto& a = curve_[i - 1];
      const auto& b = curve_[i];
      const float t = (v - a.first) / (b.first - a.first);
      return static_cast<int>(std::lround(a.second + t * (b.second - a.second)));
    }
  }
  return curve_.back().second;
}

void Battery::attach(ComponentHost& host) {
  host.expose(percent);
  host.expose(voltage);
  host.expose(low);
  if (readCharging_) host.expose(charging);
}

void Battery::loop(uint32_t nowMs) {
  if (!readVolts_ || (sampled_ && nowMs - lastReadMs_ < intervalMs_)) return;
  sampled_ = true;
  lastReadMs_ = nowMs;
  float v = readVolts_();
  if (std::isnan(v)) return;
  if (smooth_) v = static_cast<float>(smooth_(v));
  voltage = v;
  percent = percentFor(v);
  if (percent <= lowAt_) {
    low = true;
  } else if (percent > lowAt_ + 5) {
    low = false;
  }
  if (readCharging_) charging = readCharging_();
}

void Battery::describe(ComponentInfo& info) const {
  info.type = "battery";
  info.state("percent", percent.key()).state("voltage", voltage.key()).state("low", low.key());
  if (readCharging_) info.state("charging", charging.key());
}

// Counter

Counter::Counter(const char* name, const char* unit)
    : Component(name), total(name, 0.0), rate(name_ + ".rate", 0.0f), unit_(unit ? unit : "") {}

Counter& Counter::countPin(uint8_t pin, bool pullUp) {
  hasPin_ = true;
  pin_ = pin;
  pullUp_ = pullUp;
  return *this;
}

Counter& Counter::perPulse(double amount) {
  perPulse_ = amount;
  return *this;
}

Counter& Counter::ratePer(uint32_t ms, const char* label) {
  ratePerMs_ = std::max<uint32_t>(1, ms);
  if (label && *label) {
    rateLabel_ = label;
  } else {
    rateLabel_ = ms == 1000 ? "/s" : ms == 60000 ? "/min" : ms == 3600000 ? "/h" : "";
  }
  return *this;
}

Counter& Counter::rateWindow(uint32_t ms) {
  windowMs_ = std::max<uint32_t>(1, ms);
  return *this;
}

Counter& Counter::persistent(bool on) {
  total.persistent(on);
  return *this;
}

void Counter::count(uint32_t pulses) { add(pulses * perPulse_); }

void Counter::add(double amount) {
  if (amount == 0) return;
  total = total.get() + amount;
  windowAmount_ += amount;
}

void Counter::attach(ComponentHost& host) {
  if (hasPin_) pinSlot_ = hal::attachPulseCounter(pin_, pullUp_);
  if (hasPin_ && pinSlot_ < 0) host.warn(name_ + ": no free pulse counter for its pin");
  host.expose(total);
  host.expose(rate);
  host.command(name_, [this](const std::string& arg) -> FunctionResult {
    double next = 0;
    if (arg == "reset" || arg.empty()) {
      reset();
    } else if (DeviceValue::parse(arg).to(next)) {
      total = next;
    } else {
      return FunctionResult::fail(name_ + ": expected reset or a number, got '" + arg + "'");
    }
    return static_cast<int>(std::lround(total.get()));
  });
}

void Counter::loop(uint32_t nowMs) {
  if (pinSlot_ >= 0) count(hal::takePulses(pinSlot_));
  if (!windowStarted_) {
    windowStarted_ = true;
    windowStartMs_ = nowMs;
    return;
  }
  const uint32_t elapsed = nowMs - windowStartMs_;
  if (elapsed < windowMs_) return;
  rate = static_cast<float>(windowAmount_ * ratePerMs_ / elapsed);
  windowAmount_ = 0;
  windowStartMs_ = nowMs;
}

void Counter::describe(ComponentInfo& info) const {
  info.type = "counter";
  info.function = name_;
  info.state("total", total.key()).state("rate", rate.key());
  if (!unit_.empty()) info.attr("unit", unit_);
  if (!rateLabel_.empty()) info.attr("rate_unit", unit_ + rateLabel_);
}

// Encoder

Encoder::Encoder(const char* name, uint8_t pinA, uint8_t pinB, bool pullUp)
    : Component(name), position(name, 0), hasPins_(true), pinA_(pinA), pinB_(pinB), pullUp_(pullUp) {}

Encoder::Encoder(const char* name, std::function<int32_t()> takeSteps)
    : Component(name), position(name, 0), takeSteps_(std::move(takeSteps)) {}

Encoder& Encoder::stepsPerDetent(int steps) {
  stepsPerDetent_ = std::max(1, steps);
  return *this;
}

Encoder& Encoder::reverse(bool on) {
  sign_ = on ? -1 : 1;
  return *this;
}

Encoder& Encoder::onTurn(std::function<void(int detents)> fn) {
  turnHandlers_.push_back(std::move(fn));
  return *this;
}

void Encoder::attach(ComponentHost& host) {
  if (hasPins_) slot_ = hal::attachQuadrature(pinA_, pinB_, pullUp_);
  if (hasPins_ && slot_ < 0) host.warn(name_ + ": no free encoder slot for its pins");
}

void Encoder::loop(uint32_t nowMs) {
  (void)nowMs;
  const int32_t steps = slot_ >= 0 ? hal::takeSteps(slot_) : takeSteps_ ? takeSteps_() : 0;
  if (steps == 0) return;
  remainder_ += steps * sign_;
  const int detents = static_cast<int>(remainder_ / stepsPerDetent_);
  if (detents == 0) return;
  remainder_ -= detents * stepsPerDetent_;
  position = position.get() + detents;
  for (size_t i = 0; i < turnHandlers_.size(); ++i) turnHandlers_[i](detents);
}

}  // namespace atom
