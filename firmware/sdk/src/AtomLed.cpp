#include "AtomLed.h"

#include <algorithm>

#ifdef ATOM_LED_LOCKED
#define LED_GUARD std::lock_guard<std::recursive_mutex> guard(mutex_)
#else
#define LED_GUARD
#endif

namespace atom {

namespace {

constexpr uint32_t kUpdateIntervalMs = 10;

// Particle's factory theme (system/src/system_led_signal.cpp) and signal priorities.
const LEDSystemTheme::Signal kDefaultTheme[LED_SIGNAL_COUNT] = {
    {RGB_COLOR_WHITE, LED_PATTERN_FADE, 4000},    // NETWORK_OFF
    {RGB_COLOR_GREEN, LED_PATTERN_BLINK, 200},    // NETWORK_CONNECTING
    {RGB_COLOR_GREEN, LED_PATTERN_FADE, 4000},    // NETWORK_CONNECTED
    {RGB_COLOR_CYAN, LED_PATTERN_BLINK, 200},     // CLOUD_CONNECTING
    {RGB_COLOR_CYAN, LED_PATTERN_FADE, 4000},     // CLOUD_CONNECTED
    {RGB_COLOR_BLUE, LED_PATTERN_BLINK, 500},     // LISTENING_MODE
    {RGB_COLOR_MAGENTA, LED_PATTERN_BLINK, 100},  // FIRMWARE_UPDATE
};

const LEDPriority kSignalPriority[LED_SIGNAL_COUNT] = {
    LED_PRIORITY_BACKGROUND,
    LED_PRIORITY_NORMAL,
    LED_PRIORITY_BACKGROUND,
    LED_PRIORITY_NORMAL,
    LED_PRIORITY_BACKGROUND,
    LED_PRIORITY_NORMAL,
    LED_PRIORITY_CRITICAL,
};

int rank(const LEDStatus& s, bool system) { return s.priority() * 2 + (system ? 1 : 0); }

uint8_t scale(uint32_t component, uint32_t num, uint32_t den) {
  return static_cast<uint8_t>(component * num / den);
}

uint32_t applyPattern(uint32_t color, LEDPattern pattern, uint32_t ticks, uint32_t period) {
  if (period == 0) return color;
  uint32_t num = period;
  uint32_t den = period;
  if (pattern == LED_PATTERN_BLINK) {
    if (ticks >= period / 2) return 0;
  } else if (pattern == LED_PATTERN_FADE) {
    // Fades out over the first half of the period and back in over the second.
    den = period / 2;
    if (den == 0) return color;
    num = ticks < den ? den - ticks : ticks - den;
  } else {
    return color;
  }
  return (static_cast<uint32_t>(scale((color >> 16) & 0xff, num, den)) << 16) |
         (static_cast<uint32_t>(scale((color >> 8) & 0xff, num, den)) << 8) |
         scale(color & 0xff, num, den);
}

}  // namespace

uint16_t ledPatternPeriod(LEDPattern pattern, LEDSpeed speed) {
  switch (pattern) {
    case LED_PATTERN_BLINK:
      return speed == LED_SPEED_NORMAL ? 200 : speed > LED_SPEED_NORMAL ? 100 : 500;
    case LED_PATTERN_FADE:
      return speed == LED_SPEED_NORMAL ? 4000 : speed > LED_SPEED_NORMAL ? 1000 : 8000;
    default:
      return 0;
  }
}

LEDStatus::LEDStatus(uint32_t color, LEDPattern pattern, LEDPriority priority)
    : LEDStatus(color, pattern, LED_SPEED_NORMAL, priority) {}

LEDStatus::LEDStatus(uint32_t color, LEDPattern pattern, LEDSpeed speed, LEDPriority priority)
    : LEDStatus(color, pattern, ledPatternPeriod(pattern, speed), priority) {}

LEDStatus::LEDStatus(uint32_t color, LEDPattern pattern, uint16_t period, LEDPriority priority)
    : color_(color), pattern_(pattern), period_(period), priority_(priority) {}

LEDStatus::LEDStatus(LEDPattern pattern, LEDPriority priority)
    : LEDStatus(RGB_COLOR_WHITE, pattern, priority) {}

LEDStatus::~LEDStatus() {
  if (active_) LEDService::instance().deactivate(this);
}

void LEDStatus::setActive(bool active) {
  if (active) {
    LEDService::instance().activate(this);
  } else if (active_) {
    LEDService::instance().deactivate(this);
  }
}

LEDStatus& LEDStatus::whenConnected(bool only) {
  whenConnected_ = only;
  setActive(true);
  return *this;
}

LEDSystemTheme::LEDSystemTheme() { LEDService::instance().getTheme(signals_); }

void LEDSystemTheme::setColor(LEDSignal signal, uint32_t color) { signals_[signal].color = color; }
uint32_t LEDSystemTheme::color(LEDSignal signal) const { return signals_[signal].color; }

void LEDSystemTheme::setPattern(LEDSignal signal, LEDPattern pattern) {
  signals_[signal].pattern = pattern;
}
LEDPattern LEDSystemTheme::pattern(LEDSignal signal) const { return signals_[signal].pattern; }

void LEDSystemTheme::setSpeed(LEDSignal signal, LEDSpeed speed) {
  signals_[signal].period = ledPatternPeriod(signals_[signal].pattern, speed);
}
void LEDSystemTheme::setPeriod(LEDSignal signal, uint16_t period) {
  signals_[signal].period = period;
}
uint16_t LEDSystemTheme::period(LEDSignal signal) const { return signals_[signal].period; }

void LEDSystemTheme::setSignal(LEDSignal signal, uint32_t color, LEDPattern pattern, LEDSpeed speed) {
  setSignal(signal, color, pattern, ledPatternPeriod(pattern, speed));
}

void LEDSystemTheme::setSignal(
    LEDSignal signal,
    uint32_t color,
    LEDPattern pattern,
    uint16_t period) {
  signals_[signal] = {color, pattern, period};
}

void LEDSystemTheme::apply() const { LEDService::instance().setTheme(signals_); }

void LEDSystemTheme::restoreDefault() { LEDService::instance().setTheme(kDefaultTheme); }

RGBClass RGB;

void RGBClass::control(bool enable) { LEDService::instance().controlled_ = enable; }
bool RGBClass::controlled() const { return LEDService::instance().controlled_; }

void RGBClass::color(uint8_t r, uint8_t g, uint8_t b) {
  color((static_cast<uint32_t>(r) << 16) | (static_cast<uint32_t>(g) << 8) | b);
}

void RGBClass::color(uint32_t rgb) { LEDService::instance().rgbColor_ = rgb & 0xffffff; }

// The LED redraws from device.loop(), so `update` has nothing to defer; it stays for Particle
// source compatibility.
void RGBClass::brightness(uint8_t value, bool update) {
  (void)update;
  LEDService::instance().brightness_ = value;
}

uint8_t RGBClass::brightness() const { return LEDService::instance().brightness_; }

void RGBClass::onChange(std::function<void(uint8_t r, uint8_t g, uint8_t b)> handler) {
  LEDService::instance().onChange_ = std::move(handler);
}

LEDService& LEDService::instance() {
  // Never destroyed, so LEDStatus globals can deactivate from their destructors at any time.
  static LEDService* service = new LEDService();
  return *service;
}

LEDService::LEDService() {
  for (int i = 0; i < LED_SIGNAL_COUNT; ++i) {
    signals_[i].system_ = true;
    signals_[i].setPriority(kSignalPriority[i]);
  }
  setTheme(kDefaultTheme);
}

void LEDService::begin(StatusDisplay& display) {
  LED_GUARD;
  display_ = &display;
  shown_ = false;
  display_->begin();
}

void LEDService::update(uint32_t nowMs) {
  LED_GUARD;
  if (!display_) return;
  // Signed, so a caller that read millis() just before the LED thread redrew sees a negative gap.
  const int32_t elapsed = updated_ ? static_cast<int32_t>(nowMs - lastUpdateMs_) : 0;
  if (updated_ && elapsed < static_cast<int32_t>(kUpdateIntervalMs)) return;
  updated_ = true;
  lastUpdateMs_ = nowMs;

  uint32_t color = 0;
  if (controlled_) {
    color = rgbColor_;
  } else if (LEDStatus* shown = top()) {
    LEDStatus& top = *shown;
    if (top.pattern_ != shownPattern_ || top.period_ != shownPeriod_) {
      shownPattern_ = top.pattern_;
      shownPeriod_ = top.period_;
      ticks_ = 0;  // restart the animation
    } else if (shownPeriod_ > 0) {
      ticks_ = (ticks_ + static_cast<uint32_t>(elapsed)) % shownPeriod_;
    }
    if (top.pattern_ == LED_PATTERN_CUSTOM) {
      top.update(static_cast<uint32_t>(elapsed));
      color = top.color_;
    } else {
      color = applyPattern(top.color_, top.pattern_, ticks_, shownPeriod_);
    }
    if (top.off_) color = 0;
  }

  const uint8_t r = scale((color >> 16) & 0xff, brightness_, 255);
  const uint8_t g = scale((color >> 8) & 0xff, brightness_, 255);
  const uint8_t b = scale(color & 0xff, brightness_, 255);
  const uint32_t out = (static_cast<uint32_t>(r) << 16) | (static_cast<uint32_t>(g) << 8) | b;
  if (shown_ && out == lastShown_) return;
  shown_ = true;
  lastShown_ = out;
  display_->show(r, g, b);
  if (onChange_) onChange_(r, g, b);
}

// The highest-ranked active status that may show now: one that shows only while connected waits
// for the cloud-connected signal.
LEDStatus* LEDService::top() const {
  const bool connected = signals_[LED_SIGNAL_CLOUD_CONNECTED].active_;
  for (LEDStatus* status : active_) {
    if (!status->whenConnected_ || connected) return status;
  }
  return nullptr;
}

void LEDService::startSignal(LEDSignal signal) { signals_[signal].setActive(true); }

void LEDService::stopSignal(LEDSignal signal) { signals_[signal].setActive(false); }

bool LEDService::signalStarted(LEDSignal signal) const { return signals_[signal].isActive(); }

void LEDService::activate(LEDStatus* status) {
  LED_GUARD;
  deactivate(status);
  const int r = rank(*status, status->system_);
  auto it = std::find_if(active_.begin(), active_.end(), [r](const LEDStatus* s) {
    return rank(*s, s->system_) <= r;
  });
  active_.insert(it, status);
  status->active_ = true;
}

void LEDService::deactivate(LEDStatus* status) {
  LED_GUARD;
  active_.erase(std::remove(active_.begin(), active_.end(), status), active_.end());
  status->active_ = false;
}

void LEDService::setTheme(const LEDSystemTheme::Signal* signals) {
  LED_GUARD;
  for (int i = 0; i < LED_SIGNAL_COUNT; ++i) {
    signals_[i].setColor(signals[i].color);
    signals_[i].setPattern(signals[i].pattern);
    signals_[i].setPeriod(signals[i].period);
  }
}

void LEDService::getTheme(LEDSystemTheme::Signal* signals) const {
  LED_GUARD;
  for (int i = 0; i < LED_SIGNAL_COUNT; ++i) {
    signals[i] = {signals_[i].color(), signals_[i].pattern(), signals_[i].period()};
  }
}

}  // namespace atom
