// AtomAutomation.h — timers and triggers, so a sketch says what should happen when instead of
// comparing millis() by hand. Both run from device.loop(), never from an interrupt, so their
// callbacks may do anything loop() may.
//
//   device.every(5000, [] { report(); });
//   device.after(500, [] { device.wifi().reboot(); });
//   device.when(temperature).above(30, 1).forAtLeast(60000).then([] { fan.on(); });
//
// Uses only std types so it can be host-tested.

#ifndef ATOM_AUTOMATION_H
#define ATOM_AUTOMATION_H

#include <cstdint>
#include <functional>
#include <memory>
#include <string>
#include <vector>

#include "AtomComponents.h"
#include "AtomState.h"

namespace atom {

using TimerId = uint32_t;

// Runs callbacks later or repeatedly. AtomClient owns one and ticks it from loop().
class Scheduler {
 public:
  using Clock = std::function<uint32_t()>;

  void setClock(Clock clock) { clock_ = std::move(clock); }
  uint32_t now() const { return clock_ ? clock_() : now_; }

  // Runs `fn` every `ms`, first `ms` from now. A late tick runs once, not once per missed period.
  TimerId every(uint32_t ms, std::function<void()> fn);
  // Runs `fn` once, `ms` from now.
  TimerId after(uint32_t ms, std::function<void()> fn);
  // Stops a timer. Safe to call with an id that already ran or was cancelled, or with 0.
  void cancel(TimerId id);
  bool pending(TimerId id) const;

  // A function that runs `fn` once calls to it have stopped for `ms`, such as saving settings
  // after the last turn of a dial.
  std::function<void()> debounce(uint32_t ms, std::function<void()> fn);
  // A function that runs `fn` at most once per `ms`: the first call at once, and the last call of
  // each burst when the period ends, so the final value is never lost.
  std::function<void()> throttle(uint32_t ms, std::function<void()> fn);

  void tick(uint32_t nowMs);

 private:
  struct Timer {
    TimerId id;
    uint32_t due;
    uint32_t period;  // 0: runs once
    std::function<void()> fn;
    bool dead;
  };

  TimerId schedule(uint32_t ms, uint32_t period, std::function<void()> fn);

  Clock clock_;
  uint32_t now_ = 0;
  TimerId nextId_ = 1;
  std::vector<Timer> timers_;
};

// Watches a state and fires when a condition has held long enough, and again when it clears.
// `active` is a State<bool>, so a trigger can drive an output directly:
//
//   Trigger leak(water, "leak-alarm");        // exposes variable leak-alarm
//   leak.above(5).forAtLeast(2000).bind(siren).publish("alerts/leak");
//   device.add(leak);
//
// A value that is not a number (a sensor before its first reading) never matches above(),
// below() or between().
class Trigger : public Component {
 public:
  explicit Trigger(StateBase& source, const char* name = "");

  State<bool> active;

  // Active while the value is above `level`. With `hysteresis`, clears only once the value is
  // back at or below level - hysteresis, so a reading hovering at the line does not flicker.
  Trigger& above(double level, double hysteresis = 0);
  Trigger& below(double level, double hysteresis = 0);
  // Inclusive.
  Trigger& between(double low, double high);
  // Equal as numbers when both are numbers (so 1, 1.0 and "1" match), else as text.
  Trigger& equals(const DeviceValue& value);
  // For a State<bool>: active while it is true or false.
  Trigger& isTrue() { return equals(DeviceValue(true)); }
  Trigger& isFalse() { return equals(DeviceValue(false)); }
  // Any condition at all: active while `test(value)` returns true.
  Trigger& matches(std::function<bool(const DeviceValue&)> test);

  // The condition must hold this long before the trigger fires. Default 0.
  Trigger& forAtLeast(uint32_t ms);
  Trigger& then(std::function<void()> fn);
  // Runs when an active trigger clears.
  Trigger& otherwise(std::function<void()> fn);
  // Publishes {"active": true/false, "value": <source value>} on both edges.
  Trigger& publish(const char* event);
  template <typename Target>
  Trigger& bind(Target& target) {
    active.bind(target);
    return *this;
  }

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;
  void describe(ComponentInfo& info) const override;

 private:
  enum class Kind { Above, Below, Between, Equals, Custom };

  bool matchesNow(bool wasActive) const;

  StateBase& source_;
  Kind kind_ = Kind::Above;
  double a_ = 0;
  double b_ = 0;
  DeviceValue equals_;
  std::function<bool(const DeviceValue&)> custom_;
  uint32_t holdMs_ = 0;
  std::function<void()> then_;
  std::function<void()> otherwise_;
  std::string publishEvent_;
  ComponentHost* host_ = nullptr;
  bool holding_ = false;
  uint32_t holdingSinceMs_ = 0;
};

}  // namespace atom

#endif  // ATOM_AUTOMATION_H
