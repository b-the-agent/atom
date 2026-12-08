// AtomState.h — reactive state. A State<T> holds one typed value. Assigning it runs its
// listeners and bound outputs at once and marks it changed; device.loop() then sends it to Atom,
// publishes it, and saves it, so an assignment never waits on the network.
//
// Uses only std types so it can be host-tested.

#ifndef ATOM_STATE_H
#define ATOM_STATE_H

#include <cmath>
#include <cstdint>
#include <functional>
#include <string>
#include <type_traits>
#include <utility>
#include <vector>

#include "AtomHardware.h"
#include "AtomProtocol.h"

namespace atom {

class StateBase;

// What a remote function returns to its caller: a value, or an error the caller sees.
struct FunctionResult {
  int value = 0;
  std::string error;

  FunctionResult(int v = 0) : value(v) {}
  static FunctionResult fail(std::string message) {
    FunctionResult r(-1);
    r.error = std::move(message);
    return r;
  }
};

using CommandHandler = std::function<FunctionResult(const std::string& arg)>;

// What states and components need from the device. AtomClient implements it; tests fake it.
class ComponentHost {
 public:
  virtual ~ComponentHost() = default;
  // Makes the state a cloud variable (loading it first when it is persistent).
  virtual void expose(StateBase& state) = 0;
  // Registers a remote function.
  virtual void command(const std::string& name, CommandHandler handler) = 0;
  // Subscribes to events whose names start with `prefix`. Adds a listener; never replaces one.
  virtual void listen(const std::string& prefix, std::function<void(const DeviceEvent&)> cb) = 0;
  // Publishes an event now. False while offline.
  virtual bool emit(const std::string& name, const std::string& data) = 0;
  // A warning in the serial log and the device's Telemetry tab.
  virtual void warn(const std::string& text) = 0;
  // A telemetry record: one numeric field on a channel.
  virtual void record(const std::string& channel, const std::string& field, double value) = 0;
};

// The untyped part of a State, which the device syncs, publishes and stores.
class StateBase {
 public:
  explicit StateBase(std::string key) : key_(std::move(key)) {}
  virtual ~StateBase() = default;
  StateBase(const StateBase&) = delete;
  StateBase& operator=(const StateBase&) = delete;

  // The cloud variable's name. Empty for a local state, which device.expose() refuses.
  const std::string& key() const { return key_; }
  virtual DeviceValue value() const = 0;
  // Sets the state from a value the cloud, an event or storage sent. False, with the reason in
  // `error`, when the value does not convert to the state's type or accept() refuses it.
  virtual bool assign(const DeviceValue& v, std::string* error = nullptr) = 0;
  // Sets the state from text a person or device sent, such as a function argument. A text state
  // keeps it exactly; others read it as a JSON scalar or a word such as on.
  virtual bool assignText(const std::string& text, std::string* error = nullptr) = 0;
  // Whether `next` differs from `last` by enough to send; see minChange().
  virtual bool differs(const DeviceValue& last, const DeviceValue& next) const {
    return last != next;
  }
  // Describes a writable state for Atom's controls: type "state", its kind, range and options.
  virtual void describe(ComponentInfo& info) const = 0;

  // Counts changes, so the device sees a change without the state knowing who is watching.
  uint32_t revision() const { return revision_; }
  bool isWritable() const { return writable_; }
  bool isPersistent() const { return persistent_; }
  const std::string& publishEvent() const { return publishEvent_; }
  const std::string& publishField() const { return publishField_; }
  // The revision a follow() event last produced, so the device does not publish it back.
  uint32_t followedRevision() const { return followedRevision_; }

  // Called once by the host when the state is exposed: subscribes its follow() events and, when
  // writable, registers the remote function named after it.
  void attach(ComponentHost& host);
  bool attached() const { return host_ != nullptr; }

 protected:
  void touched() { ++revision_; }
  void setWritable(bool on);
  void setPersistent(bool on) { persistent_ = on; }
  void setPublish(const char* event, const char* field);
  void addFollow(const char* event, const char* field);
  void warn(const std::string& text);

 private:
  struct Follow {
    std::string event;
    std::string field;
  };

  void listenTo(const Follow& follow);
  void registerCommand();

  std::string key_;
  uint32_t revision_ = 0;
  uint32_t followedRevision_ = 0;
  bool writable_ = false;
  bool persistent_ = false;
  std::string publishEvent_;
  std::string publishField_;
  std::vector<Follow> follows_;
  ComponentHost* host_ = nullptr;
};

namespace detail {

template <typename T>
DeviceValue toDeviceValue(const T& v) {
  if constexpr (std::is_same<T, bool>::value) {
    return DeviceValue(v);
  } else if constexpr (std::is_integral<T>::value) {
    return DeviceValue(static_cast<long long>(v));
  } else if constexpr (std::is_floating_point<T>::value) {
    // An unknown reading (NaN) reads as null, not as 0.
    return std::isnan(v) ? DeviceValue() : DeviceValue(static_cast<double>(v));
  } else {
    return DeviceValue(v);
  }
}

template <typename T>
bool sameValue(const T& a, const T& b) {
  if constexpr (std::is_floating_point<T>::value) {
    if (std::isnan(a) || std::isnan(b)) return std::isnan(a) && std::isnan(b);
  }
  return a == b;
}

template <typename T>
using Exactly = typename std::common_type<T>::type;  // stops deduction: callers name T

template <typename T>
constexpr bool isText() {
  return !std::is_arithmetic<T>::value;
}

// How text a person or device sent reads as a T: see DeviceValue::text() and parse().
template <typename T>
DeviceValue fromText(const std::string& raw) {
  return isText<T>() ? DeviceValue::text(raw) : DeviceValue::parse(raw);
}

template <typename T>
const char* expected() {
  if constexpr (std::is_same<T, bool>::value) {
    return "on or off";
  } else if constexpr (std::is_integral<T>::value) {
    return "a whole number";
  } else if constexpr (std::is_floating_point<T>::value) {
    return "a number";
  } else {
    return "text";
  }
}

}  // namespace detail

// One typed value: bool, any integer, float, double, std::string or Arduino String.
//
//   State<bool> power("power", false);
//   power.onChange([](bool on) { Serial.println(on ? "on" : "off"); });
//   power.bind(relay);               // relay.set(power) now and on every change
//   power.follow("switch/state", "state");  // take the value from an event's field
//   power.writable().persistent();   // the cloud may set it; it survives a reboot
//   power = true;
//
// bind() drives something else from this state; follow() takes this state's value from something
// else. A key makes it a cloud variable once passed to device.expose().
template <typename T>
class State : public StateBase {
 public:
  using Listener = std::function<void(const T&)>;

  explicit State(std::string key = "", T initial = T())
      : StateBase(std::move(key)), value_(std::move(initial)) {}

  const T& get() const { return value_; }
  operator const T&() const { return value_; }

  // Sets the value, clamped to range(). Listeners run only when the value changes. Returns false
  // when accept() refuses it.
  bool set(T next) {
    clamp(next);
    if (accept_ && !accept_(next)) return false;
    if (detail::sameValue(next, value_)) return true;
    value_ = std::move(next);
    touched();
    const T current = value_;  // a listener may set the state again
    for (size_t i = 0; i < listeners_.size(); ++i) listeners_[i](current);
    return true;
  }
  State& operator=(const T& v) {
    set(v);
    return *this;
  }
  template <typename U = T>
  typename std::enable_if<std::is_same<U, bool>::value>::type toggle() {
    set(!value_);
  }

  // Runs on every change, after the value is stored. Not called for the current value.
  State& onChange(Listener listener) {
    listeners_.push_back(std::move(listener));
    return *this;
  }

  // Calls target.set(value) now and on every change: an LEDStatus, Relay or another State. A
  // number bound to an Output is written as its level, 0 to 1. With `transform`, uses
  // transform(value) instead.
  template <typename Target>
  State& bind(Target& target) {
    return bind(target, [](const T& v) { return v; });
  }
  template <typename Target, typename Fn>
  State& bind(Target& target, Fn transform) {
    drive(target, transform(value_));
    return onChange([&target, transform](const T& v) { drive(target, transform(v)); });
  }

  // Computes this state from several others, now and whenever any of them changes:
  //   tooHot.derive([](float t, float target) { return t > target + 2; }, temperature, target);
  template <typename Fn, typename... Sources>
  State& derive(Fn fn, State<Sources>&... sources) {
    static_assert(sizeof...(Sources) > 0, "derive() needs at least one source state");
    const auto recompute = [this, fn, &sources...]() { this->set(fn(sources.get()...)); };
    recompute();
    int unused[] = {(sources.onChange([recompute](const Sources&) { recompute(); }), 0)...};
    (void)unused;
    return *this;
  }

  // Takes this state's value from another state, now and on every change.
  template <typename U>
  State& follow(State<U>& source) {
    return follow(source, [](const U& u) { return T(u); });
  }
  template <typename U, typename Fn>
  State& follow(State<U>& source, Fn transform) {
    set(transform(source.get()));
    source.onChange([this, transform](const U& u) { this->set(transform(u)); });
    return *this;
  }
  // Takes this state's value from a field of every event whose name starts with `event`. An empty
  // field reads the whole payload, such as "on". A missing or malformed field is logged and
  // ignored, never read as false or 0. Needs the state exposed, or a component added.
  State& follow(const char* event, const char* field = "") {
    addFollow(event, field);
    return *this;
  }

  // Publishes `event` on every change, with data {"<field>": value} (or the bare value when the
  // field is empty), from the next device.loop() while connected.
  State& publish(const char* event, const char* field = "") {
    setPublish(event, field);
    return *this;
  }

  // Lets the cloud set the state by calling the remote function named after its key with the
  // new value, such as `atom call lamp brightness 40`.
  State& writable(bool on = true) {
    setWritable(on);
    return *this;
  }
  // Saves the value to flash about a second after it changes and restores it at boot.
  State& persistent(bool on = true) {
    setPersistent(on);
    return *this;
  }

  // Clamps every value to [min, max].
  template <typename U = T>
  typename std::enable_if<std::is_arithmetic<U>::value && !std::is_same<U, bool>::value, State&>::type
  range(T min, T max) {
    hasRange_ = true;
    min_ = min;
    max_ = max;
    set(value_);
    return *this;
  }
  // Refuses values `allowed` returns false for, such as a mode outside {"heat", "cool"}.
  State& accept(std::function<bool(const T&)> allowed) {
    accept_ = std::move(allowed);
    return *this;
  }
  // Sends a number to Atom only once it moves by at least `delta` from the last value sent, so a
  // noisy sensor does not flood the link. Listeners still see every change.
  State& minChange(double delta) {
    minChange_ = delta;
    return *this;
  }

  DeviceValue value() const override { return detail::toDeviceValue(value_); }

  void describe(ComponentInfo& info) const override {
    info.name = key();
    info.type = "state";
    info.function = isWritable() ? key() : "";
    info.state("value", key());
    if constexpr (std::is_same<T, bool>::value) {
      info.attr("kind", "bool");
    } else if constexpr (std::is_integral<T>::value) {
      info.attr("kind", "int");
    } else if constexpr (std::is_floating_point<T>::value) {
      info.attr("kind", "float");
    } else {
      info.attr("kind", "text");
    }
    if constexpr (std::is_arithmetic<T>::value && !std::is_same<T, bool>::value) {
      if (hasRange_) {
        info.attr("min", detail::toDeviceValue(min_));
        info.attr("max", detail::toDeviceValue(max_));
      }
    }
  }

  bool assign(const DeviceValue& v, std::string* error = nullptr) override {
    T next = value_;
    if (!v.to(next)) {
      if (error) *error = std::string("expected ") + detail::expected<T>() + ", got '" + v.toText() + "'";
      return false;
    }
    if (!set(std::move(next))) {
      if (error) *error = "'" + v.toText() + "' is not allowed";
      return false;
    }
    return true;
  }

  bool assignText(const std::string& text, std::string* error = nullptr) override {
    return assign(detail::fromText<T>(text), error);
  }

  bool differs(const DeviceValue& last, const DeviceValue& next) const override {
    if (minChange_ > 0) {
      double a = 0;
      double b = 0;
      if (last.to(a) && next.to(b)) return std::fabs(a - b) >= minChange_;
    }
    return last != next;
  }

 private:
  template <typename Target, typename V>
  static void drive(Target& target, const V& v) {
    if constexpr (std::is_base_of<Output, Target>::value && std::is_arithmetic<V>::value &&
                  !std::is_same<V, bool>::value) {
      target.write(static_cast<float>(v));
    } else {
      target.set(v);
    }
  }

  void clamp(T& v) const {
    if constexpr (std::is_arithmetic<T>::value && !std::is_same<T, bool>::value) {
      if (!hasRange_) return;
      if (v < min_) v = min_;
      if (v > max_) v = max_;
    }
  }

  T value_;
  std::vector<Listener> listeners_;
  std::function<bool(const T&)> accept_;
  bool hasRange_ = false;
  T min_ = T();
  T max_ = T();
  double minChange_ = 0;
};

// A text state limited to a list of options, such as a mode. Anything else is refused, and Atom
// shows a writable Choice as a dropdown.
//   Choice mode("mode", {"eco", "normal", "boost"}, "normal");
class Choice : public State<std::string> {
 public:
  Choice(std::string key, std::vector<std::string> options, std::string initial = "")
      : State<std::string>(std::move(key), initial.empty() && !options.empty() ? options[0] : initial),
        options_(std::move(options)) {
    accept([this](const std::string& v) { return is(v); });
  }
  using State<std::string>::operator=;

  const std::vector<std::string>& options() const { return options_; }
  bool is(const std::string& option) const {
    for (const std::string& o : options_) {
      if (o == option) return true;
    }
    return false;
  }
  // Moves to the next option, wrapping around: handy for a button that cycles modes.
  void next() {
    for (size_t i = 0; i < options_.size(); ++i) {
      if (options_[i] == get()) {
        set(options_[(i + 1) % options_.size()]);
        return;
      }
    }
  }

  void describe(ComponentInfo& info) const override {
    State<std::string>::describe(info);
    info.attrs.clear();
    info.attr("kind", "choice");
    info.options = options_;
  }

 private:
  std::vector<std::string> options_;
};

}  // namespace atom

#endif  // ATOM_STATE_H
