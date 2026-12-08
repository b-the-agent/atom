// Host tests for State<T> and the components, with a fake device and fake pins.
#include "AtomAutomation.h"
#include "AtomComponents.h"
#include "AtomInputs.h"

#include <cassert>
#include <cmath>
#include <iostream>
#include <map>

using namespace atom;

namespace {

std::map<uint8_t, bool> digitalPins;
std::map<uint8_t, uint8_t> pwmPins;
std::map<uint8_t, bool> inputPins;  // the level each input pin reads
std::map<uint8_t, uint16_t> tones;
std::map<uint8_t, uint16_t> servos;
uint32_t fakePulses = 0;
int32_t fakeSteps = 0;

}  // namespace

namespace atom {
namespace hal {
void outputMode(uint8_t) {}
void inputMode(uint8_t pin, bool pullUp) { inputPins[pin] = pullUp; }
void writeDigital(uint8_t pin, bool high) { digitalPins[pin] = high; }
void writePwm(uint8_t pin, uint8_t duty) { pwmPins[pin] = duty; }
bool readDigital(uint8_t pin) { return inputPins[pin]; }
void tone(uint8_t pin, uint16_t hz) { tones[pin] = hz; }
void servo(uint8_t pin, uint16_t us) { servos[pin] = us; }
int attachPulseCounter(uint8_t, bool) { return 0; }
uint32_t takePulses(int) {
  const uint32_t n = fakePulses;
  fakePulses = 0;
  return n;
}
int attachQuadrature(uint8_t, uint8_t, bool) { return 0; }
int32_t takeSteps(int) {
  const int32_t n = fakeSteps;
  fakeSteps = 0;
  return n;
}
}  // namespace hal
}  // namespace atom

namespace {

int testsPassed = 0;

void pass(const char* name) {
  ++testsPassed;
  std::cout << "  [PASS] " << name << "\n";
}

struct FakeHost : ComponentHost {
  std::vector<StateBase*> exposed;
  std::map<std::string, CommandHandler> commands;
  std::vector<std::pair<std::string, std::function<void(const DeviceEvent&)>>> listeners;
  std::vector<std::pair<std::string, std::string>> emitted;
  std::vector<std::string> warnings;

  void expose(StateBase& state) override {
    exposed.push_back(&state);
    state.attach(*this);
  }
  void command(const std::string& name, CommandHandler handler) override { commands[name] = handler; }
  void listen(const std::string& prefix, std::function<void(const DeviceEvent&)> cb) override {
    listeners.emplace_back(prefix, cb);
  }
  bool emit(const std::string& name, const std::string& data) override {
    emitted.emplace_back(name, data);
    return true;
  }
  void warn(const std::string& text) override { warnings.push_back(text); }
  void record(const std::string&, const std::string&, double) override {}

  void deliver(const std::string& name, const std::string& data) {
    DeviceEvent event;
    event.name = name;
    event.data = data;
    for (auto& l : listeners) {
      if (matchEventPrefix(l.first, name)) l.second(event);
    }
  }
  FunctionResult call(const std::string& name, const std::string& arg) {
    assert(commands.count(name));
    return commands[name](arg);
  }
  bool exposes(const std::string& key) const {
    for (StateBase* s : exposed) {
      if (s->key() == key) return true;
    }
    return false;
  }
};

struct FakeOutput : Output {
  float level = -1;
  void write(float l) override { level = l; }
};

void testStateNotifiesOnlyOnChange() {
  State<int> count("count", 1);
  int calls = 0;
  int seen = 0;
  count.onChange([&](const int& v) {
    ++calls;
    seen = v;
  });
  const uint32_t rev = count.revision();
  count = 1;
  assert(calls == 0 && count.revision() == rev);
  count = 5;
  assert(calls == 1 && seen == 5 && count.revision() == rev + 1);
  pass("State notifies listeners and bumps its revision only on change");
}

void testStateRangeAcceptAndAssign() {
  State<int> level("level", 50);
  level.range(0, 100);
  level = 140;
  assert(level == 100);

  std::string error;
  assert(!level.assign(DeviceValue("bright"), &error));
  assert(level == 100);
  assert(error.find("whole number") != std::string::npos);
  assert(level.assign(DeviceValue("40")) && level == 40);

  State<std::string> mode("mode", "heat");
  mode.accept([](const std::string& m) { return m == "heat" || m == "cool"; });
  assert(!mode.assign(DeviceValue("dance"), &error) && mode.get() == "heat");
  assert(mode.assign(DeviceValue("cool")) && mode.get() == "cool");

  // A missing or malformed bool never reads as false.
  State<bool> on("on", true);
  assert(!on.assign(DeviceValue()) && on);
  assert(!on.assign(DeviceValue(2)) && on);
  assert(on.assign(DeviceValue("OFF")) && !on);
  pass("State clamps to range(), refuses accept() and malformed values");
}

void testStateBindAndFollow() {
  FakeOutput out;
  State<bool> power("power", true);
  power.bind(out);
  assert(out.level == 1.0f);  // applied at once
  power = false;
  assert(out.level == 0.0f);

  State<float> celsius("c", 20.0f);
  State<float> fahrenheit("f");
  fahrenheit.follow(celsius, [](float c) { return c * 9 / 5 + 32; });
  assert(std::fabs(fahrenheit - 68.0f) < 1e-4);
  celsius = 100;
  assert(std::fabs(fahrenheit - 212.0f) < 1e-4);
  pass("bind() drives a target and follow() derives from a state, both at once and on change");
}

void testStateMinChangeAndUnknownReading() {
  State<float> t("t");
  t.minChange(0.5);
  assert(!t.differs(DeviceValue(20.0), DeviceValue(20.4)));
  assert(t.differs(DeviceValue(20.0), DeviceValue(19.5)));
  assert(t.differs(DeviceValue("a"), DeviceValue("b")));

  State<float> unknown("u", NAN);
  int calls = 0;
  unknown.onChange([&](const float&) { ++calls; });
  unknown = NAN;
  assert(calls == 0);
  assert(unknown.value().isNull());
  pass("minChange() gates sending, and NaN is one unknown value that reads as null");
}

void testStateFollowsEventsAndWarnsOnBadOnes() {
  FakeHost host;
  State<bool> power("power", false);
  power.follow("switch/state", "state");
  host.expose(power);

  host.deliver("switch/state", R"({"state":"on","source":"touch"})");
  assert(power);
  host.deliver("switch/state", R"({"state":"purple"})");
  assert(power && host.warnings.size() == 1);
  host.deliver("switch/state", R"({"source":"boot"})");
  assert(power && host.warnings.size() == 2);
  host.deliver("other/state", R"({"state":"off"})");
  assert(power);

  // Followed after it was exposed: subscribes at once.
  State<int> level("level", 0);
  host.expose(level);
  level.follow("dial", "");
  host.deliver("dial", "42");
  assert(level == 42);
  pass("follow() reads an event field, and logs missing or malformed ones without changing the state");
}

void testWritableStateRegistersAFunction() {
  FakeHost host;
  State<int> brightness("brightness", 10);
  brightness.range(0, 100);
  host.expose(brightness);
  assert(!host.commands.count("brightness"));
  brightness.writable();

  FunctionResult r = host.call("brightness", "40");
  assert(r.error.empty() && r.value == 40 && brightness == 40);
  r = host.call("brightness", "lots");
  assert(!r.error.empty() && brightness == 40);
  pass("writable() lets the cloud set the state by calling the function named after it");
}

void testTextStatesKeepTextExactly() {
  FakeHost host;
  State<std::string> pin("pin", "");
  pin.writable().follow("pin/set");
  host.expose(pin);
  assert(host.call("pin", "007").error.empty() && pin.get() == "007");
  assert(host.call("pin", "+15551234567").error.empty() && pin.get() == "+15551234567");
  assert(host.call("pin", "\"quoted\"").error.empty() && pin.get() == "quoted");
  host.deliver("pin/set", "1.50");
  assert(pin.get() == "1.50");

  State<int> count("count", 0);
  count.writable();
  host.expose(count);
  assert(host.call("count", "007").value == 7);
  pass("text states keep what was sent; numbers still parse");
}

void testNumbersBindToOutputsAsLevels() {
  FakeOutput out;
  State<float> duty("duty", 0.25f);
  duty.bind(out);
  assert(std::fabs(out.level - 0.25f) < 1e-6);
  State<int> percent("percent", 40);
  percent.bind(out, [](int p) { return p / 100.0f; });
  assert(std::fabs(out.level - 0.4f) < 1e-6);
  pass("a number bound to an Output writes its level instead of switching it fully on");
}

void testFollowedChangesAreMarked() {
  FakeHost host;
  State<bool> power("power", false);
  power.follow("switch/state", "state").publish("switch/state", "state");
  host.expose(power);
  power = true;  // local: the device should publish it
  assert(power.followedRevision() != power.revision());
  host.deliver("switch/state", R"({"state":"off"})");
  assert(!power && power.followedRevision() == power.revision());
  const uint32_t marked = power.followedRevision();
  host.deliver("switch/state", R"({"state":"off"})");  // no change: keeps the mark
  assert(power.followedRevision() == marked);
  pass("changes from follow() are marked so the device does not publish them back");
}

void testSwitch() {
  FakeHost host;
  Switch pump("pump");
  pump.attach(host);
  assert(host.exposes("pump"));
  assert(host.call("pump", "on").value == 1 && pump.isOn());
  assert(host.call("pump", "").value == 0 && !pump.isOn());
  assert(host.call("pump", "toggle").value == 1);
  assert(!host.call("pump", "sideways").error.empty() && pump.isOn());
  pass("Switch takes on, off and toggle, and refuses anything else");
}

void testLightCommandsAndBindings() {
  FakeHost host;
  Light lamp("lamp");
  lamp.attach(host);
  assert(host.exposes("lamp") && host.exposes("lamp.brightness") && host.exposes("lamp.color"));

  FakeOutput out;
  lamp.bind(out);
  assert(out.level == 0.0f);

  FunctionResult r = host.call("lamp", "40%");
  assert(r.error.empty() && r.value == 40 && lamp.isOn() && lamp.brightness == 40);
  assert(std::fabs(out.level - 0.4f) < 1e-6);

  r = host.call("lamp", "0");
  assert(r.value == 0 && !lamp.isOn() && lamp.brightness == 40 && out.level == 0.0f);

  r = host.call("lamp", "on, #00ff80 brightness 50");
  assert(r.error.empty() && lamp.isOn() && lamp.brightness == 50 && lamp.color == 0x00ff80u);
  assert(lamp.color.value().stringVal == "#00ff80");
  assert(lamp.shownColor() == 0x008040u);

  r = host.call("lamp", "off");
  r = host.call("lamp", "red");
  assert(lamp.isOn() && lamp.color == 0xff0000u);

  r = host.call("lamp", "blorp");
  assert(!r.error.empty());
  assert(!lamp.color.assign(DeviceValue("#12345")));

  LEDStatus status(Color::Black);
  lamp.bind(status);
  assert(status.isActive() && status.isOn() && status.color() == 0x800000u);
  lamp.off();
  assert(status.isOff());
  status.setActive(false);

  FakeOutput r1, g1, b1;
  lamp.on();
  lamp.color = Color::rgb(255, 0, 255);
  lamp.bind(r1, g1, b1);
  assert(std::fabs(r1.level - 128 / 255.0f) < 1e-6 && g1.level == 0.0f);
  pass("Light parses on/off/levels/colors and drives outputs, LEDStatus and RGB pins");
}

void testFanPresets() {
  FakeHost host;
  Fan fan("fan");
  fan.attach(host);
  assert(host.exposes("fan.speed"));
  assert(host.call("fan", "low").value == 33 && fan.isOn());
  assert(host.call("fan", "high").value == 100);
  assert(!host.call("fan", "red").error.empty());
  pass("Fan takes low, medium and high presets but no colors");
}

void testButtonGestures() {
  FakeHost host;
  bool down = false;
  int presses = 0, clicks = 0, holds = 0, doubles = 0;
  Button button("b", [&] { return down; });
  button.onPress([&] { ++presses; })
      .onClick([&] { ++clicks; })
      .onHold(1000, [&] { ++holds; })
      .publish("b/gesture");
  button.attach(host);

  uint32_t now = 1000;
  auto step = [&](bool d, uint32_t ms) {
    down = d;
    for (uint32_t t = 0; t < ms; t += 5) button.loop(now += 5);
  };

  // A 10 ms bounce is shorter than the debounce and is not a press.
  step(true, 10);
  step(false, 100);
  assert(presses == 0 && clicks == 0);

  step(true, 100);
  step(false, 100);
  assert(presses == 1 && clicks == 1 && holds == 0);
  assert(host.emitted.size() == 1 && host.emitted[0].second == R"({"action":"click"})");

  // Held: one hold, and its release is not a click.
  step(true, 1500);
  assert(holds == 1);
  step(false, 100);
  assert(clicks == 1 && holds == 1);

  // With a double-click handler, one click waits and two clicks make a double click.
  button.onDoubleClick([&] { ++doubles; });
  step(true, 60);
  step(false, 60);
  assert(clicks == 1);
  step(true, 60);
  step(false, 60);
  assert(doubles == 1 && clicks == 1);
  step(true, 60);
  step(false, 400);
  assert(clicks == 2 && doubles == 1);
  pass("Button debounces, and tells clicks, holds and double clicks apart");
}

void testButtonOnAPin() {
  FakeHost host;
  int clicks = 0;
  Button button("boot", 7);  // active-low
  button.onClick([&] { ++clicks; });
  button.attach(host);
  assert(inputPins[7]);  // pull-up on, so it idles high: released
  uint32_t now = 0;
  for (int i = 0; i < 20; ++i) button.loop(now += 5);
  assert(!button.isPressed());
  inputPins[7] = false;
  for (int i = 0; i < 20; ++i) button.loop(now += 5);
  assert(button.isPressed());
  inputPins[7] = true;
  for (int i = 0; i < 20; ++i) button.loop(now += 5);
  assert(clicks == 1);
  pass("Button on a pin is active-low with the pull-up by default");
}

void testThermostatHysteresis() {
  FakeHost host;
  Thermostat t("thermostat", 20.0f);
  t.attach(host);
  FakeOutput heater;
  t.heating.bind(heater);
  assert(t.action.get() == "idle" && heater.level == 0.0f);

  t.temperature = 19.6f;  // inside the band: stays off
  assert(!t.heating);
  t.temperature = 19.4f;
  assert(t.heating && heater.level == 1.0f && t.action.get() == "heating");
  t.temperature = 19.9f;  // keeps heating up to the target
  assert(t.heating);
  t.temperature = 20.0f;
  assert(!t.heating && t.action.get() == "idle");

  t.temperature = 20.6f;
  assert(!t.cooling);  // heat mode never cools
  FunctionResult r = host.call("thermostat", "cool 20.2");
  assert(r.error.empty() && t.mode.get() == "cool" && std::fabs(t.target - 20.2f) < 1e-5);
  assert(t.cooling && t.action.get() == "cooling");

  assert(!host.call("thermostat", "dance").error.empty());
  assert(!t.mode.assign(DeviceValue("dance")));
  host.call("thermostat", "off");
  assert(!t.cooling && !t.heating && t.action.get() == "off");
  pass("Thermostat heats and cools with hysteresis and takes modes and targets");
}

void testCoverTravelTime() {
  FakeHost host;
  Cover blinds("blinds");
  blinds.travelTime(10000);
  FakeOutput up, down;
  blinds.bind(up, down);
  blinds.attach(host);

  uint32_t now = 0;
  blinds.loop(now);
  FunctionResult r = host.call("blinds", "open");
  assert(r.value == 100 && blinds.motion.get() == "opening" && up.level == 1.0f && down.level == 0.0f);
  for (int i = 0; i < 50; ++i) blinds.loop(now += 100);
  assert(blinds.position == 50);
  for (int i = 0; i < 60; ++i) blinds.loop(now += 100);
  assert(blinds.position == 100 && blinds.motion.get() == "stopped" && up.level == 0.0f);

  host.call("blinds", "30%");
  assert(blinds.motion.get() == "closing" && down.level == 1.0f && up.level == 0.0f);
  for (int i = 0; i < 80; ++i) blinds.loop(now += 100);
  assert(blinds.position == 30 && blinds.motion.get() == "stopped" && down.level == 0.0f);
  assert(!host.call("blinds", "140").error.empty());
  pass("Cover estimates its position from travelTime() and stops at the target");
}

void testCoverMovedBeforeTheFirstLoop() {
  Cover gate("gate");
  gate.travelTime(10000);
  gate.open();
  gate.loop(60000);  // boot took a minute: that is not travel
  assert(gate.position == 0 && gate.motion.get() == "opening");
  gate.loop(61000);
  assert(gate.position == 10);
  gate.halt();
  assert(gate.motion.get() == "stopped");
  pass("Cover starts its clock on the first loop() and halt() stops it");
}

void testCoverReportedPosition() {
  Cover door("door");
  door.moveTo(60);
  assert(door.motion.get() == "opening");
  door.position = 40;
  assert(door.motion.get() == "opening");
  door.position = 60;
  assert(door.motion.get() == "stopped");
  pass("Cover without travelTime() stops when the sketch reports the target position");
}

void testSensor() {
  FakeHost host;
  float reading = 21.0f;
  Sensor<float> temperature("temperature", "°C");
  temperature.read([&] { return reading; }).every(1000);
  assert(temperature.value.value().isNull());
  temperature.attach(host);
  assert(host.exposes("temperature") && !host.exposes("temperature.unit"));
  ComponentInfo info;
  temperature.describe(info);
  assert(info.type == "sensor" && info.attrs[0].second.stringVal == "°C");
  temperature.loop(5000);
  assert(temperature == 21.0f);
  reading = 22.0f;
  temperature.loop(5500);
  assert(temperature == 21.0f);
  temperature.loop(6000);
  assert(temperature == 22.0f);
  pass("Sensor reads right away, then every interval, and is null until its first reading");
}


void testSchedulerTimers() {
  Scheduler s;
  uint32_t t = 1000;
  s.setClock([&] { return t; });
  int every = 0, once = 0;
  s.every(100, [&] { ++every; });
  const TimerId later = s.after(250, [&] { ++once; });
  s.tick(t += 99);
  assert(every == 0);
  s.tick(t += 1);
  assert(every == 1);
  s.tick(t += 1000);  // late: runs once, not ten times
  assert(every == 2 && once == 1 && !s.pending(later));
  s.tick(t += 50);
  assert(every == 2);
  s.tick(t += 50);
  assert(every == 3);

  // A callback may cancel itself and schedule more.
  TimerId self = 0;
  int runs = 0;
  self = s.every(10, [&] {
    ++runs;
    s.cancel(self);
    s.after(5, [&] { runs += 10; });
  });
  s.tick(t += 10);
  s.tick(t += 10);
  s.tick(t += 10);
  assert(runs == 11);
  s.cancel(0);
  pass("every() and after() run on time, catch up once, and survive changes from callbacks");
}

void testDebounceAndThrottle() {
  Scheduler s;
  uint32_t t = 0;
  s.setClock([&] { return t; });
  int saves = 0;
  auto save = s.debounce(1000, [&] { ++saves; });
  for (int i = 0; i < 5; ++i) {
    save();
    s.tick(t += 300);
  }
  assert(saves == 0);
  s.tick(t += 1000);
  assert(saves == 1);

  int sends = 0;
  auto send = s.throttle(1000, [&] { ++sends; });
  send();
  assert(sends == 1);  // the first call runs at once
  s.tick(t += 100);
  send();
  send();
  assert(sends == 1);
  s.tick(t += 899);
  assert(sends == 1);
  s.tick(t += 1);
  assert(sends == 2);  // the burst's last call is not lost
  s.tick(t += 5000);
  assert(sends == 2);
  pass("debounce() waits for quiet and throttle() keeps the first and last call of a burst");
}

void testDeriveAndChoice() {
  State<float> temp("t", 20.0f);
  State<float> target("g", 21.0f);
  State<bool> tooHot("hot");
  tooHot.derive([](float t, float g) { return t > g + 2; }, temp, target);
  assert(!tooHot);
  temp = 23.5f;
  assert(tooHot);
  target = 22.0f;
  assert(!tooHot);

  Choice mode("mode", {"eco", "normal", "boost"}, "normal");
  assert(!mode.assign(DeviceValue("turbo")) && mode.get() == "normal");
  mode.next();
  assert(mode.get() == "boost");
  mode.next();
  assert(mode.get() == "eco");
  Choice first("first", {"a", "b"});
  assert(first.get() == "a");

  mode.writable();
  ComponentInfo info;
  mode.describe(info);
  assert(info.type == "state" && info.function == "mode" && info.options.size() == 3);
  assert(info.attrs.size() == 1 && info.attrs[0].second.stringVal == "choice");
  pass("derive() recomputes from any source, and Choice refuses anything off its list");
}

void testTriggerHysteresisAndHold() {
  FakeHost host;
  State<float> temp("temperature", NAN);
  Trigger hot(temp, "too-hot");
  int fired = 0, cleared = 0;
  hot.above(30, 2).forAtLeast(1000).then([&] { ++fired; }).otherwise([&] { ++cleared; }).publish("alerts/hot");
  hot.attach(host);
  assert(host.exposes("too-hot"));

  uint32_t t = 0;
  hot.loop(t);
  assert(!hot.active);  // unknown never matches
  temp = 31;
  hot.loop(t += 500);  // the hold starts here
  hot.loop(t += 999);
  assert(!hot.active && fired == 0);
  hot.loop(t += 1);
  assert(hot.active && fired == 1);
  assert(host.emitted.back().second == R"({"active":true,"value":31})");

  temp = 29;  // above 30 - 2: stays active
  hot.loop(t += 10);
  assert(hot.active && cleared == 0);
  temp = 28;
  hot.loop(t += 10);
  assert(!hot.active && cleared == 1);

  // A blip shorter than the hold restarts the clock.
  temp = 31;
  hot.loop(t += 10);
  temp = 25;
  hot.loop(t += 900);
  temp = 31;
  hot.loop(t += 10);
  hot.loop(t += 900);
  assert(!hot.active && fired == 1);
  pass("Trigger waits out forAtLeast(), honors hysteresis, and ignores unknown readings");
}

void testTriggerEquals() {
  State<std::string> mode("mode", "heat");
  Trigger cooling(mode);
  cooling.equals(DeviceValue("cool"));
  cooling.loop(0);
  assert(!cooling.active);
  mode = "cool";
  cooling.loop(1);
  assert(cooling.active);

  State<bool> door("door", false);
  Trigger open(door);
  open.isTrue();
  door = true;
  open.loop(0);
  assert(open.active);

  State<int> level("level", 1);
  Trigger one(level);
  one.equals(DeviceValue(1.0));
  one.loop(0);
  assert(one.active);
  ComponentInfo info;
  one.describe(info);
  assert(info.type.empty());  // unnamed: not announced
  pass("Trigger.equals() compares numbers as numbers and text as text");
}

void testSensorFilters() {
  Sensor<float> smooth("s");
  smooth.smooth(0.5);
  smooth = 10;
  assert(smooth == 10.0f);  // the first reading starts the average
  smooth = 20;
  assert(smooth == 15.0f);
  smooth = NAN;
  assert(std::isnan(smooth.get()));
  smooth = 20;
  assert(smooth == 17.5f);  // NaN did not poison the average

  Sensor<float> spiky("p");
  spiky.median(3);
  spiky = 10;
  spiky = 11;
  spiky = 500;  // spike
  assert(spiky == 11.0f);
  spiky = 12;
  assert(spiky == 12.0f);

  Sensor<int> moisture("m", "%");
  moisture.calibrate(2900, 0, 1200, 100);
  moisture = 2050;
  assert(moisture == 50);
  pass("Sensor smooths, takes medians and calibrates, in order, skipping unknown readings");
}

void testBinarySensor() {
  FakeHost host;
  bool raw = true;
  int opens = 0, closes = 0;
  BinarySensor door("door", [&] { return raw; });
  door.kind("door").debounce(50).onActivate([&] { ++opens; }).onDeactivate([&] { ++closes; });
  door.attach(host);
  uint32_t t = 0;
  door.loop(t);
  assert(door.isActive() && opens == 1);  // open at boot reads as open at once
  raw = false;
  door.loop(t += 20);
  raw = true;
  door.loop(t += 20);
  door.loop(t += 100);
  assert(door.isActive() && closes == 0);  // a bounce is not a close
  raw = false;
  door.loop(t += 10);
  door.loop(t += 50);
  assert(!door.isActive() && closes == 1);
  ComponentInfo info;
  door.describe(info);
  assert(info.type == "binary_sensor" && info.attrs[0].second.stringVal == "door");
  pass("BinarySensor takes the boot reading as is and debounces changes");
}

void testBattery() {
  FakeHost host;
  float volts = 4.2f;
  Battery battery;
  battery.read([&] { return volts; }).every(1000).lowAt(15);
  battery.attach(host);
  assert(host.exposes("battery") && host.exposes("battery.voltage") && !host.exposes("battery.charging"));
  assert(battery.percentFor(3.65f) == 30);
  assert(battery.percentFor(2.5f) == 0 && battery.percentFor(4.5f) == 100);
  Trigger critical(battery.percent, "critical");
  critical.below(10).attach(host);
  critical.loop(0);
  assert(std::isnan(battery.percent.get()) && !critical.active);
  uint32_t t = 0;
  battery.loop(t);
  assert(battery.percent == 100 && !battery.low);
  volts = 3.4f;
  battery.loop(t += 1000);
  assert(battery.percent == 10 && battery.low);
  volts = 3.55f;  // 18 %: inside the 5-point band, stays low
  battery.loop(t += 1000);
  assert(battery.low);
  volts = 3.7f;
  battery.loop(t += 1000);
  assert(!battery.low);

  Battery pack("pack");
  pack.cells(2);
  assert(pack.percentFor(7.4f) == 40);
  pass("Battery interpolates its curve, scales by cells, and holds low with hysteresis");
}

void testCounter() {
  FakeHost host;
  Counter water("water", "L");
  water.countPin(27).perPulse(0.5).rateWindow(10000);
  water.attach(host);
  uint32_t t = 0;
  water.loop(t);
  fakePulses = 40;
  water.loop(t += 5000);
  assert(water.total == 20.0);
  fakePulses = 20;
  water.loop(t += 5000);
  assert(water.total == 30.0 && std::fabs(water.rate - 180.0f) < 1e-3);  // 30 L in 10 s
  assert(host.call("water", "reset").value == 0 && water.total == 0.0);
  assert(host.call("water", "120").value == 120);
  assert(!host.call("water", "lots").error.empty());
  ComponentInfo info;
  water.describe(info);
  assert(info.attrs[1].second.stringVal == "L/min");
  pass("Counter totals pulses, computes a rate per minute, and can be reset or set");
}

void testEncoder() {
  FakeHost host;
  State<int> level("level", 50);
  level.range(0, 100);
  Encoder dial("dial", 1, 2);
  dial.bind(level, 5);
  dial.attach(host);
  fakeSteps = 6;  // one detent and a half
  dial.loop(0);
  assert(level == 55 && dial.position == 1);
  fakeSteps = 2;  // completes the second detent
  dial.loop(1);
  assert(level == 60);
  fakeSteps = -40;
  dial.loop(2);
  assert(level == 10 && dial.position == -8);
  fakeSteps = -400;
  dial.loop(3);
  assert(level == 0);  // clamped by the target's range
  dial.reverse();
  fakeSteps = 4;
  dial.loop(4);
  assert(level == 0);
  pass("Encoder counts whole detents, keeps the remainder, and respects the target's range");
}

void testServoMotor() {
  FakeHost host;
  FakeOutput out;
  ServoMotor vent("vent", 0, 90);
  vent.bind(out).speed(45);
  vent.attach(host);
  assert(out.level == 0.0f);
  assert(host.call("vent", "90").value == 90);
  uint32_t t = 0;
  vent.loop(t);
  vent.loop(t += 1000);
  assert(vent.angle == 45 && std::fabs(out.level - 0.5f) < 1e-6);
  vent.loop(t += 1500);
  assert(vent.angle == 90);
  assert(host.call("vent", "-30").value == 60);
  assert(host.call("vent", "center").value == 45);
  assert(!host.call("vent", "120").error.empty());
  vent.angle = 10;  // set directly: becomes the target, no drift back
  vent.loop(t += 5000);
  assert(vent.angle == 10 && vent.targetAngle() == 10);
  pass("ServoMotor moves at its speed, takes relative and named positions, and writes its level");
}

void testBuzzer() {
  FakeHost host;
  FakeOutput out;
  Buzzer buzzer("buzzer", out);
  buzzer.attach(host);
  assert(out.level == 0.0f);
  assert(host.call("buzzer", "double").value == 1);
  uint32_t t = 0;
  buzzer.loop(t);
  assert(out.level == 1.0f);
  buzzer.loop(t += 100);
  assert(out.level == 0.0f);
  buzzer.loop(t += 100);
  assert(out.level == 1.0f);
  buzzer.loop(t += 100);
  assert(out.level == 0.0f && !buzzer.sounding);

  buzzer.alarm();
  buzzer.loop(t += 1);
  buzzer.loop(t += 3000);
  assert(buzzer.sounding);  // repeats until silenced
  assert(host.call("buzzer", "off").value == 0 && out.level == 0.0f);
  assert(!host.call("buzzer", "kazoo").error.empty());
  pass("Buzzer plays patterns on time, repeats the alarm, and goes quiet on off");
}

struct FakePixels : PixelOutput {
  std::vector<uint32_t> px = std::vector<uint32_t>(10, 0xdeadbeef);
  int shows = 0;
  uint16_t count() const override { return static_cast<uint16_t>(px.size()); }
  void setPixel(uint16_t i, uint32_t rgb) override { px[i] = rgb; }
  void show() override { ++shows; }
};

void testLedStrip() {
  FakeHost host;
  FakePixels pixels;
  LedStrip strip("shelf", pixels);
  strip.attach(host);
  assert(host.exposes("shelf.effect"));
  strip.loop(0);
  assert(pixels.px[3] == 0 && pixels.shows == 1);
  strip.loop(100);
  assert(pixels.shows == 1);  // solid and unchanged: no redraw

  assert(host.call("shelf", "red 50%").error.empty());
  strip.loop(200);
  assert(pixels.px[0] == 0x800000u);
  assert(host.call("shelf", "rainbow").error.empty() && strip.effect.get() == "rainbow");
  strip.loop(300);
  const uint32_t before = pixels.px[0];
  strip.loop(1300);
  assert(pixels.px[0] != before && pixels.px[0] != pixels.px[5]);  // moving, and varies along the strip
  assert(!host.call("shelf", "disco").error.empty());
  host.call("shelf", "off");
  strip.loop(1400);
  assert(pixels.px[0] == 0 && pixels.px[9] == 0);

  ComponentInfo info;
  info.name = "shelf";
  strip.describe(info);
  assert(info.type == "light" && info.options.size() == 5 && info.states.back().first == "effect");
  pass("LedStrip renders solid colors once and animates effects, and goes dark when off");
}

void testComponentDescriptions() {
  Light lamp("lamp");
  ComponentInfo info;
  info.name = "lamp";
  lamp.describe(info);
  assert(info.type == "light" && info.function == "lamp");
  assert(info.states.size() == 3 && info.states[1].first == "brightness" && info.states[1].second == "lamp.brightness");

  const std::string hello = buildHelloFrame({}, {"lamp"}, "1.0", {}, {info});
  assert(hello.find(R"("components":[{"name":"lamp","type":"light","function":"lamp","states":{"power":"lamp","brightness":"lamp.brightness","color":"lamp.color"},"min":0,"max":100,"unit":"%"}])") != std::string::npos);
  assert(buildHelloFrame({}, {}, "1.0").find("components") == std::string::npos);

  State<int> level("level", 3);
  level.range(0, 10).writable();
  ComponentInfo s;
  level.describe(s);
  assert(s.type == "state" && s.function == "level" && s.attrs.size() == 3);
  pass("components and writable states describe themselves for device.hello");
}

}  // namespace

int main() {
  std::cout << "State and components\n";
  testStateNotifiesOnlyOnChange();
  testStateRangeAcceptAndAssign();
  testStateBindAndFollow();
  testStateMinChangeAndUnknownReading();
  testStateFollowsEventsAndWarnsOnBadOnes();
  testWritableStateRegistersAFunction();
  testTextStatesKeepTextExactly();
  testNumbersBindToOutputsAsLevels();
  testFollowedChangesAreMarked();
  testSwitch();
  testLightCommandsAndBindings();
  testFanPresets();
  testButtonGestures();
  testButtonOnAPin();
  testThermostatHysteresis();
  testCoverTravelTime();
  testCoverMovedBeforeTheFirstLoop();
  testCoverReportedPosition();
  testSensor();
  testSchedulerTimers();
  testDebounceAndThrottle();
  testDeriveAndChoice();
  testTriggerHysteresisAndHold();
  testTriggerEquals();
  testSensorFilters();
  testBinarySensor();
  testBattery();
  testCounter();
  testEncoder();
  testServoMotor();
  testBuzzer();
  testLedStrip();
  testComponentDescriptions();
  std::cout << testsPassed << " passed\n";
  return 0;
}
