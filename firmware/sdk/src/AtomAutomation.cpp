#include "AtomAutomation.h"

#include <algorithm>
#include <cmath>

namespace atom {

TimerId Scheduler::schedule(uint32_t ms, uint32_t period, std::function<void()> fn) {
  if (!fn) return 0;
  const TimerId id = nextId_++;
  if (nextId_ == 0) nextId_ = 1;
  timers_.push_back(Timer{id, now() + ms, period, std::move(fn), false});
  return id;
}

TimerId Scheduler::every(uint32_t ms, std::function<void()> fn) {
  return schedule(ms, ms > 0 ? ms : 1, std::move(fn));
}

TimerId Scheduler::after(uint32_t ms, std::function<void()> fn) { return schedule(ms, 0, std::move(fn)); }

void Scheduler::cancel(TimerId id) {
  for (Timer& t : timers_) {
    if (t.id == id) t.dead = true;
  }
}

bool Scheduler::pending(TimerId id) const {
  for (const Timer& t : timers_) {
    if (t.id == id && !t.dead) return true;
  }
  return false;
}

std::function<void()> Scheduler::debounce(uint32_t ms, std::function<void()> fn) {
  auto timer = std::make_shared<TimerId>(0);
  return [this, ms, fn, timer]() {
    cancel(*timer);
    *timer = after(ms, fn);
  };
}

std::function<void()> Scheduler::throttle(uint32_t ms, std::function<void()> fn) {
  struct Gate {
    bool ran = false;
    uint32_t lastRunMs = 0;
    TimerId trailing = 0;
  };
  auto gate = std::make_shared<Gate>();
  return [this, ms, fn, gate]() {
    const uint32_t t = now();
    if (!gate->ran || t - gate->lastRunMs >= ms) {
      cancel(gate->trailing);
      gate->ran = true;
      gate->lastRunMs = t;
      fn();
    } else if (!pending(gate->trailing)) {
      gate->trailing = after(gate->lastRunMs + ms - t, [gate, fn, this]() {
        gate->lastRunMs = now();
        fn();
      });
    }
  };
}

void Scheduler::tick(uint32_t nowMs) {
  now_ = nowMs;
  // By index and from copies: a callback may add or cancel timers, which can move the vector.
  const size_t count = timers_.size();
  for (size_t i = 0; i < count; ++i) {
    if (timers_[i].dead || static_cast<int32_t>(nowMs - timers_[i].due) < 0) continue;
    const std::function<void()> fn = timers_[i].fn;
    if (timers_[i].period == 0) {
      timers_[i].dead = true;
    } else {
      timers_[i].due += timers_[i].period;
      if (static_cast<int32_t>(nowMs - timers_[i].due) >= 0) timers_[i].due = nowMs + timers_[i].period;
    }
    fn();
  }
  timers_.erase(
      std::remove_if(timers_.begin(), timers_.end(), [](const Timer& t) { return t.dead; }),
      timers_.end());
}

Trigger::Trigger(StateBase& source, const char* name)
    : Component(name ? name : ""), active(name_, false), source_(source) {}

Trigger& Trigger::above(double level, double hysteresis) {
  kind_ = Kind::Above;
  a_ = level;
  b_ = std::fabs(hysteresis);
  return *this;
}

Trigger& Trigger::below(double level, double hysteresis) {
  kind_ = Kind::Below;
  a_ = level;
  b_ = std::fabs(hysteresis);
  return *this;
}

Trigger& Trigger::between(double low, double high) {
  kind_ = Kind::Between;
  a_ = std::min(low, high);
  b_ = std::max(low, high);
  return *this;
}

Trigger& Trigger::equals(const DeviceValue& value) {
  kind_ = Kind::Equals;
  equals_ = value;
  return *this;
}

Trigger& Trigger::matches(std::function<bool(const DeviceValue&)> test) {
  kind_ = Kind::Custom;
  custom_ = std::move(test);
  return *this;
}

Trigger& Trigger::forAtLeast(uint32_t ms) {
  holdMs_ = ms;
  return *this;
}

Trigger& Trigger::then(std::function<void()> fn) {
  then_ = std::move(fn);
  return *this;
}

Trigger& Trigger::otherwise(std::function<void()> fn) {
  otherwise_ = std::move(fn);
  return *this;
}

Trigger& Trigger::publish(const char* event) {
  publishEvent_ = event ? event : "";
  return *this;
}

bool Trigger::matchesNow(bool wasActive) const {
  const DeviceValue v = source_.value();
  if (kind_ == Kind::Custom) return custom_ && custom_(v);
  if (kind_ == Kind::Equals) {
    double x = 0;
    double y = 0;
    if (v.type != ValueType::String && equals_.type != ValueType::String && v.to(x) && equals_.to(y)) {
      return x == y;
    }
    bool bx = false;
    bool by = false;
    if (equals_.type == ValueType::Bool && v.to(bx) && equals_.to(by)) return bx == by;
    return !v.isNull() && v.toText() == equals_.toText();
  }
  double x = 0;
  if (v.type == ValueType::String || !v.to(x)) return false;
  switch (kind_) {
    case Kind::Above:
      return wasActive ? x > a_ - b_ : x > a_;
    case Kind::Below:
      return wasActive ? x < a_ + b_ : x < a_;
    case Kind::Between:
      return x >= a_ && x <= b_;
    default:
      return false;
  }
}

void Trigger::attach(ComponentHost& host) {
  host_ = &host;
  if (!name_.empty()) host.expose(active);
}

void Trigger::loop(uint32_t nowMs) {
  const bool wasActive = active;
  const bool now = matchesNow(wasActive);
  if (!now) {
    holding_ = false;
    if (wasActive) {
      active = false;
      if (otherwise_) otherwise_();
    }
  } else if (!wasActive) {
    if (!holding_) {
      holding_ = true;
      holdingSinceMs_ = nowMs;
    }
    if (nowMs - holdingSinceMs_ >= holdMs_) {
      active = true;
      if (then_) then_();
    }
  }
  if (active.get() != wasActive && host_ && !publishEvent_.empty()) {
    host_->emit(publishEvent_, buildJsonObject({{"active", active.get()}, {"value", source_.value()}}));
  }
}

void Trigger::describe(ComponentInfo& info) const {
  if (name_.empty()) return;
  info.type = "trigger";
  info.state("active", name_);
  if (!source_.key().empty()) info.state("source", source_.key());
}

}  // namespace atom
