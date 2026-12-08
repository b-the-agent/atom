// AtomInputs.h — components that read the world: sensors, buttons, contacts, batteries,
// pulse counters and rotary encoders. Each reads from device.loop() (or an interrupt, for
// counters and encoders) and reports through public State members.
//
// Uses only std types so it can be host-tested.

#ifndef ATOM_INPUTS_H
#define ATOM_INPUTS_H

#include <algorithm>
#include <cmath>
#include <cstdint>
#include <functional>
#include <limits>
#include <memory>
#include <string>
#include <utility>
#include <vector>

#include "AtomComponents.h"
#include "AtomHardware.h"
#include "AtomState.h"

namespace atom {

namespace detail {
template <typename T>
T unknownReading() {
  if constexpr (std::is_floating_point<T>::value) {
    return std::numeric_limits<T>::quiet_NaN();
  } else {
    return T();
  }
}

// Steps applied to each raw reading, in the order they were added.
using Filter = std::function<double(double)>;
Filter smoothing(double alpha);
Filter medianOf(size_t window);
Filter linear(double rawA, double valueA, double rawB, double valueB);
}  // namespace detail

// A reading: temperature, humidity, a voltage, a soil probe.
//   variable <name>: the reading, null until the first one. The unit goes to Atom with the
//   component, so the console labels the reading.
//
//   Sensor<float> temperature("temperature", "°C");
//   temperature.read([] { return bme.readTemperature(); }).every(10000).smooth(0.3).minChange(0.1);
template <typename T>
class Sensor : public Component {
 public:
  explicit Sensor(const char* name, const char* unit = "")
      : Component(name), value(name, detail::unknownReading<T>()), unit_(unit ? unit : "") {}

  State<T> value;

  const T& get() const { return value.get(); }
  operator const T&() const { return value.get(); }
  // Takes a reading the sketch made itself, through the same filters as read().
  Sensor& operator=(const T& reading) {
    take(reading);
    return *this;
  }

  // Reads the sensor with `reader` from device.loop(), first right away and then every interval.
  Sensor& read(std::function<T()> reader) {
    reader_ = std::move(reader);
    return *this;
  }
  Sensor& every(uint32_t intervalMs) {
    intervalMs_ = intervalMs;
    return *this;
  }
  Sensor& minChange(double delta) {
    value.minChange(delta);
    return *this;
  }

  // Filters for numeric sensors, applied to every reading in the order they are added. A reading
  // that is not a number (NaN) skips them and reports as unknown.
  //
  // Exponential smoothing: each reading moves the value `alpha` (0-1] of the way to it, so 0.2
  // follows slowly and 1 does not smooth at all.
  Sensor& smooth(double alpha) { return filter(detail::smoothing(alpha)); }
  // The median of the last `window` readings, which drops single spikes that smoothing would
  // only spread out.
  Sensor& median(size_t window) { return filter(detail::medianOf(window)); }
  // Maps raw readings onto real units through two known points, such as an ADC count of 1200 at
  // 0 % moisture and 2900 at 100 %.
  Sensor& calibrate(double rawA, double valueA, double rawB, double valueB) {
    return filter(detail::linear(rawA, valueA, rawB, valueB));
  }
  // Any other conversion.
  Sensor& calibrate(std::function<double(double)> convert) { return filter(std::move(convert)); }

  // Also records every reading on the Telemetry tab, as channel <name>, field "value".
  Sensor& record(bool on = true) {
    record_ = on;
    return *this;
  }
  Sensor& onChange(typename State<T>::Listener listener) {
    value.onChange(std::move(listener));
    return *this;
  }
  template <typename Target, typename... Transform>
  Sensor& bind(Target& target, Transform... transform) {
    value.bind(target, transform...);
    return *this;
  }

  void attach(ComponentHost& host) override {
    host_ = &host;
    host.expose(value);
  }

  void loop(uint32_t nowMs) override {
    if (!reader_ || (sampled_ && nowMs - lastReadMs_ < intervalMs_)) return;
    sampled_ = true;
    lastReadMs_ = nowMs;
    take(reader_());
  }

  void describe(ComponentInfo& info) const override {
    info.type = "sensor";
    info.state("value", value.key());
    if (!unit_.empty()) info.attr("unit", unit_);
  }

 private:
  Sensor& filter(detail::Filter f) {
    static_assert(std::is_arithmetic<T>::value, "filters work on numeric sensors");
    filters_.push_back(std::move(f));
    return *this;
  }

  void take(T reading) {
    if constexpr (std::is_arithmetic<T>::value && !std::is_same<T, bool>::value) {
      double x = static_cast<double>(reading);
      if (!filters_.empty() && !std::isnan(x)) {
        for (const auto& f : filters_) x = f(x);
        reading = std::is_integral<T>::value ? static_cast<T>(std::lround(x)) : static_cast<T>(x);
      }
    }
    value = reading;
    if (record_ && host_) {
      double v = 0;
      if (detail::toDeviceValue(reading).to(v)) host_->record(name_, "value", v);
    }
  }

  std::string unit_;
  std::vector<detail::Filter> filters_;
  std::function<T()> reader_;
  uint32_t intervalMs_ = 5000;
  uint32_t lastReadMs_ = 0;
  bool sampled_ = false;
  bool record_ = false;
  ComponentHost* host_ = nullptr;
};

// A push button, debounced, with clicks, double clicks and holds. Has no cloud variable; publish()
// sends its gestures as events.
//
//   Button boot("boot", 0);  // GPIO0 to ground: active-low with the internal pull-up
//   boot.onClick([] { lamp.toggle(); }).onHold(3000, [] { device.startSetupPortal(); });
class Button : public Component {
 public:
  using Handler = std::function<void()>;

  // A button on a pin. ActiveLow (to ground) turns on the internal pull-up.
  Button(const char* name, uint8_t pin, Polarity polarity = Polarity::ActiveLow);
  // Anything else that can be pressed, such as a region of a touchscreen.
  Button(const char* name, std::function<bool()> isPressed);

  Button& onPress(Handler handler);
  Button& onRelease(Handler handler);
  // A press and release shorter than any onHold(). With onDoubleClick() set, waits
  // doubleClickMs() for a second click first.
  Button& onClick(Handler handler);
  Button& onDoubleClick(Handler handler);
  // Once per press, when held for `ms`. The release after a hold is not a click.
  Button& onHold(uint32_t ms, Handler handler);
  Button& debounce(uint32_t ms);
  Button& doubleClickMs(uint32_t ms);
  // Publishes `event` with {"action":"click"}, "double_click" or "hold".
  Button& publish(const char* event);

  bool isPressed() const { return stable_; }

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;

 private:
  void fire(const Handler& handler, const char* action);

  bool hasPin_ = false;
  uint8_t pin_ = 0;
  bool activeLow_ = true;
  std::function<bool()> isPressed_;
  Handler press_, release_, click_, doubleClick_, hold_;
  uint32_t holdMs_ = 0;
  uint32_t debounceMs_ = 30;
  uint32_t doubleClickMs_ = 300;
  std::string publishEvent_;
  ComponentHost* host_ = nullptr;

  bool raw_ = false;
  bool stable_ = false;
  bool held_ = false;
  uint32_t rawChangedMs_ = 0;
  uint32_t pressedAtMs_ = 0;
  uint8_t clicks_ = 0;
  uint32_t clickAtMs_ = 0;
};

// Something that is on or off by itself: a door or window contact, a motion detector, a leak
// probe, a float switch.
//   variable <name>: true while active (door open, motion seen, water present)
//
//   BinarySensor door("front-door", 14);       // reed switch to ground: open reads high
//   door.kind("door").onActivate([] { chime.beep(); });
//   device.when(door.active).isTrue().forAtLeast(60000).then([] { notify(); });  // left open
class BinarySensor : public Component {
 public:
  // Active when the pin reads high (ActiveHigh) or low (ActiveLow). The pull-up is on by
  // default, which suits contacts to ground and does no harm to sensors that drive the pin.
  BinarySensor(
      const char* name,
      uint8_t pin,
      Polarity polarity = Polarity::ActiveHigh,
      bool pullUp = true);
  BinarySensor(const char* name, std::function<bool()> isActive);

  State<bool> active;

  bool isActive() const { return active; }
  // What it senses, so Atom can word it: door, window, motion, presence, leak, smoke, vibration,
  // or anything else.
  BinarySensor& kind(const char* deviceClass);
  BinarySensor& debounce(uint32_t ms);
  BinarySensor& onActivate(std::function<void()> fn);
  BinarySensor& onDeactivate(std::function<void()> fn);
  // Publishes {"active": true/false} on every change.
  BinarySensor& publish(const char* event);

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;
  void describe(ComponentInfo& info) const override;

 private:
  bool hasPin_ = false;
  uint8_t pin_ = 0;
  bool activeLow_ = false;
  bool pullUp_ = true;
  std::function<bool()> read_;
  std::string class_;
  uint32_t debounceMs_ = 50;
  bool raw_ = false;
  bool primed_ = false;
  uint32_t rawChangedMs_ = 0;
};

// A battery: the percentage from its voltage, low-battery warning, and charging state.
//   variables <name> (percent), <name>.voltage, <name>.low, and <name>.charging when read
//
//   Battery battery;
//   battery.read([] { return analogReadMilliVolts(35) * 2 / 1000.0f; }).lowAt(15);
//   battery.low.publish("battery/low", "low");
class Battery : public Component {
 public:
  using Curve = std::vector<std::pair<float, int>>;

  explicit Battery(const char* name = "battery");

  // NaN (null in Atom) until the first reading, so a trigger on it does not fire at boot.
  State<float> percent;
  State<float> voltage;
  State<bool> low;
  State<bool> charging;

  Battery& read(std::function<float()> volts);
  Battery& readCharging(std::function<bool()> isCharging);
  Battery& every(uint32_t intervalMs);
  // Voltage-to-percent points, in rising voltage. The default is a single Li-ion/LiPo cell,
  // 3.0 V empty to 4.2 V full. A plain linear battery is {{empty, 0}, {full, 100}}.
  Battery& curve(Curve points);
  // Cells in series: scales the curve, so a 2S pack reads 6.0-8.4 V.
  Battery& cells(int count);
  // low turns on at or below `percent` and off again 5 points above it.
  Battery& lowAt(int percent);
  // Voltage under load jumps around; smoothing keeps the percentage from doing the same.
  Battery& smooth(double alpha);

  // The percentage the curve gives for `volts`.
  int percentFor(float volts) const;

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;
  void describe(ComponentInfo& info) const override;

 private:
  Curve curve_;
  int cells_ = 1;
  int lowAt_ = 15;
  std::function<float()> readVolts_;
  std::function<bool()> readCharging_;
  detail::Filter smooth_;
  uint32_t intervalMs_ = 30000;
  uint32_t lastReadMs_ = 0;
  bool sampled_ = false;
};

// Counts pulses or amounts: a water or gas meter, a rain gauge, an energy meter's LED, people
// through a door. Keeps a running total and a rate.
//   variables <name> (total), <name>.rate (per minute by default)
//   function <name>: reset, or a number to set the total to
//
//   Counter water("water", "L");
//   water.countPin(27).perPulse(1 / 450.0).persistent();   // YF-S201: 450 pulses per litre
class Counter : public Component {
 public:
  explicit Counter(const char* name, const char* unit = "");

  State<double> total;
  State<float> rate;

  // Counts rising edges on `pin` with an interrupt, so no pulse is missed between loop() passes.
  Counter& countPin(uint8_t pin, bool pullUp = true);
  // How much each pulse or count() adds to the total. Default 1.
  Counter& perPulse(double amount);
  // The rate is per this period: 60000 is per minute (the default), 3600000 per hour.
  Counter& ratePer(uint32_t ms, const char* label = "");
  // How long the rate averages over. Default 10 s.
  Counter& rateWindow(uint32_t ms);
  // Saves the total, so a meter keeps counting across reboots.
  Counter& persistent(bool on = true);

  void count(uint32_t pulses = 1);
  void add(double amount);
  void reset() { total = 0; }

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;
  void describe(ComponentInfo& info) const override;

 private:
  std::string unit_;
  std::string rateLabel_ = "/min";
  int pinSlot_ = -1;
  bool hasPin_ = false;
  uint8_t pin_ = 0;
  bool pullUp_ = true;
  double perPulse_ = 1;
  uint32_t ratePerMs_ = 60000;
  uint32_t windowMs_ = 10000;
  double windowAmount_ = 0;
  uint32_t windowStartMs_ = 0;
  bool windowStarted_ = false;
};

// A rotary encoder that turns a value up and down.
//
//   Encoder dial("dial", 32, 33);
//   dial.bind(lamp.brightness, 5);   // 5 % per detent, clamped by the brightness's range
class Encoder : public Component {
 public:
  // Decoded from interrupts on both pins.
  Encoder(const char* name, uint8_t pinA, uint8_t pinB, bool pullUp = true);
  // Any other source of signed steps since the last call, such as an I2C encoder.
  Encoder(const char* name, std::function<int32_t()> takeSteps);

  // Detents turned since boot. Local: expose it to see it in Atom.
  State<int> position;

  // Quadrature steps per click. Default 4, which suits most mechanical encoders.
  Encoder& stepsPerDetent(int steps);
  Encoder& reverse(bool on = true);
  // Called with the detents turned, signed, once per loop() pass that saw any.
  Encoder& onTurn(std::function<void(int detents)> fn);
  // Adds `step` per detent to `target`.
  template <typename T>
  Encoder& bind(State<T>& target, T step) {
    return onTurn([&target, step](int detents) { target = target.get() + static_cast<T>(detents) * step; });
  }

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;

 private:
  bool hasPins_ = false;
  uint8_t pinA_ = 0;
  uint8_t pinB_ = 0;
  bool pullUp_ = true;
  int slot_ = -1;
  std::function<int32_t()> takeSteps_;
  int stepsPerDetent_ = 4;
  int sign_ = 1;
  int32_t remainder_ = 0;
  std::vector<std::function<void(int)>> turnHandlers_;
};

}  // namespace atom

#endif  // ATOM_INPUTS_H
