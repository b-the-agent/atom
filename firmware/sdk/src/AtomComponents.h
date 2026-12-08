// AtomComponents.h — ready-made device parts with a standard set of cloud variables and one
// remote function each, so a sketch declares what the device is instead of wiring it up:
//
//   Light lamp("lamp");
//   lamp.bind(ledPin).follow("switch/state");
//   device.add(lamp);
//
// Each component's states are public members (lamp.power, lamp.brightness), so everything
// State<T> offers works on them too. Uses only std types so it can be host-tested.

#ifndef ATOM_COMPONENTS_H
#define ATOM_COMPONENTS_H

#include <cmath>
#include <cstdint>
#include <functional>
#include <limits>
#include <string>
#include <vector>

#include "AtomHardware.h"
#include "AtomLed.h"
#include "AtomState.h"

namespace atom {

// Reads #rrggbb, rrggbb, 0xrrggbb or a name: white, warm, red, orange, yellow, green, cyan, blue,
// magenta, purple, pink, black.
bool parseColor(const std::string& text, uint32_t& out);
// "#rrggbb"
std::string formatColor(uint32_t color);
// Scales each channel of `color` by `percent` (0-100).
uint32_t dimColor(uint32_t color, int percent);

class Component {
 public:
  explicit Component(std::string name) : name_(std::move(name)) {}
  virtual ~Component() = default;
  Component(const Component&) = delete;
  Component& operator=(const Component&) = delete;

  const std::string& name() const { return name_; }

  // Exposes the component's states and registers its remote function. device.add() calls it.
  virtual void attach(ComponentHost& host) = 0;
  // Runs from every device.loop().
  virtual void loop(uint32_t nowMs) { (void)nowMs; }
  // Runs before something blocks loop() for a long time, such as an OTA download. Stop anything
  // that moves.
  virtual void halt() {}
  // Says what the component is, for Atom's controls. `info.name` is already set; leave
  // `info.type` empty to stay out of the list.
  virtual void describe(ComponentInfo& info) const { (void)info; }

 protected:
  std::string name_;
};

// A color, shown in Atom as "#rrggbb" and set from a hex code or a color name.
class ColorState : public State<uint32_t> {
 public:
  using State<uint32_t>::State;
  using State<uint32_t>::operator=;

  DeviceValue value() const override { return DeviceValue(formatColor(get())); }
  bool assign(const DeviceValue& v, std::string* error = nullptr) override;
};

// Something on or off: a relay, a socket, a pump.
//   variable <name>: on (true) or off (false)
//   function <name>: on, off or toggle (empty also toggles); returns 1 when on
class Switch : public Component {
 public:
  explicit Switch(const char* name, bool initial = false);

  State<bool> power;

  void on() { power = true; }
  void off() { power = false; }
  void toggle() { power.toggle(); }
  void set(bool on) { power = on; }
  bool isOn() const { return power; }

  Switch& onChange(std::function<void(bool)> listener);
  // Drives an Output, LEDStatus or State<bool> from the switch.
  template <typename Target>
  Switch& bind(Target& target) {
    power.bind(target);
    return *this;
  }
  // Mirrors another device: sets the switch from a field of an event, such as switch/state's
  // {"state":"on"}.
  Switch& follow(const char* event, const char* field = "state");
  // Publishes {"<field>": true/false} on every change.
  Switch& publish(const char* event, const char* field = "state");
  Switch& persistent(bool on = true);

  void attach(ComponentHost& host) override;
  void describe(ComponentInfo& info) const override;
};

// Something on or off with a level from 0 to 100: the base of Light and Fan.
class Dimmable : public Component {
 public:
  State<bool> power;
  State<int> level;  // percent, 0-100

  void on() { power = true; }
  void off() { power = false; }
  void toggle() { power.toggle(); }
  void set(bool on) { power = on; }
  bool isOn() const { return power; }
  // The output level from 0 to 1: the level while on, 0 while off.
  float output() const { return power ? level / 100.0f : 0.0f; }

  // Runs with the new power state when it turns on or off.
  Dimmable& onChange(std::function<void(bool)> listener);
  // Runs after any of the component's states change.
  Dimmable& onUpdate(std::function<void()> listener);
  // Drives an Output's level: off, or the level while on.
  Dimmable& bind(Output& output);
  Dimmable& follow(const char* event, const char* field = "state");
  Dimmable& publish(const char* event, const char* field = "state");
  Dimmable& persistent(bool on = true);

  void attach(ComponentHost& host) override;
  void describe(ComponentInfo& info) const override;

 protected:
  Dimmable(const char* name, const char* levelName, bool initial);
  // Reads one word of the remote function's argument that is not on/off/toggle or a level.
  virtual bool command(const std::string& word, std::string& error);
  void updated();

  std::vector<std::function<void()>> updateListeners_;
};

// A light with a brightness and a color.
//   variables <name> (on/off), <name>.brightness (0-100), <name>.color ("#rrggbb")
//   function <name>: any of on, off, toggle, 40%, #ff8800, red; a level above 0 also turns it on.
//   Returns the brightness while on, 0 while off.
class Light : public Dimmable {
 public:
  explicit Light(const char* name, bool initial = false);

  State<int>& brightness;
  ColorState color;

  // The color to show: the color dimmed to the brightness, black while off.
  uint32_t shownColor() const { return power ? dimColor(color, level) : 0; }

  using Dimmable::bind;
  // Shows the light on an LEDStatus, such as one on the status LED. Activates the status.
  Light& bind(LEDStatus& status);
  // Shows the light on an RGB LED with one output per channel.
  Light& bind(Output& red, Output& green, Output& blue);
  // Saves power, brightness and color.
  Light& persistent(bool on = true);

  void attach(ComponentHost& host) override;
  void describe(ComponentInfo& info) const override;

 protected:
  bool command(const std::string& word, std::string& error) override;
};

// A fan or anything else with a speed.
//   variables <name> (on/off), <name>.speed (0-100)
//   function <name>: any of on, off, toggle, 40%, low, medium, high. Returns the speed while on.
class Fan : public Dimmable {
 public:
  explicit Fan(const char* name, bool initial = false);

  State<int>& speed;

  void describe(ComponentInfo& info) const override;

 protected:
  bool command(const std::string& word, std::string& error) override;
};

// Keeps a temperature at a target by switching heating and cooling, with hysteresis.
//   variables <name> ("idle", "heating", "cooling" or "off"), <name>.temperature, <name>.target,
//             <name>.mode ("off", "heat", "cool" or "auto")
//   function <name>: heat, cool, auto, off, or a target such as 21.5
//
//   Thermostat thermostat("thermostat");
//   thermostat.temperature.follow(roomTemperature.value);
//   thermostat.heating.bind(heaterRelay);
class Thermostat : public Component {
 public:
  explicit Thermostat(const char* name, float target = 20.0f);

  State<float> temperature;
  State<float> target;
  State<std::string> mode;
  State<std::string> action;
  State<bool> heating;  // local: bind your heater to it
  State<bool> cooling;  // local: bind your cooler to it

  // Starts heating below target - band/2 and stops at the target; cooling starts above
  // target + band/2 and stops at the target. Default 1.0.
  Thermostat& hysteresis(float band);
  Thermostat& persistent(bool on = true);

  void attach(ComponentHost& host) override;
  void describe(ComponentInfo& info) const override;

 private:
  void control();

  float band_ = 1.0f;
};

// Blinds, a garage door, a valve: anything that moves between closed (0) and open (100).
//   variables <name> (position, 0-100), <name>.motion ("opening", "closing" or "stopped")
//   function <name>: open, close, stop, or a position such as 40. Returns the target position.
//
// The sketch moves the motor in onMove(). Without travelTime(), it reports the position itself
// (cover.position = 40) and the cover stops when it reaches the target.
class Cover : public Component {
 public:
  explicit Cover(const char* name);

  State<int> position;
  State<std::string> motion;

  void open() { moveTo(100); }
  void close() { moveTo(0); }
  void stop();
  void moveTo(int percent);
  int targetPosition() const { return target_; }

  // Called with 1 to open, -1 to close and 0 to stop.
  Cover& onMove(std::function<void(int direction)> handler);
  // Drives one output while opening and another while closing.
  Cover& bind(Output& opening, Output& closing);
  // Estimates the position from the time a full open or close takes.
  Cover& travelTime(uint32_t ms);

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;
  void halt() override { stop(); }
  void describe(ComponentInfo& info) const override;

 private:
  void drive(int direction);

  bool ticked_ = false;
  int target_ = 0;
  int direction_ = 0;
  uint32_t travelMs_ = 0;
  uint32_t lastMs_ = 0;
  float estimate_ = 0;
  std::vector<std::function<void(int)>> moveHandlers_;
};

// A valve: a Cover that Atom shows as open and closed. A motorised ball valve takes a few
// seconds to move, so give it travelTime(); a solenoid valve is better as a Switch.
class Valve : public Cover {
 public:
  using Cover::Cover;
  void describe(ComponentInfo& info) const override;
};

// A hobby servo or anything else set to an angle: a vent flap, a pointer, a latch.
//   variable <name>: the angle
//   function <name>: an angle, +10 / -10 to nudge, or min, max, center
//
//   ServoOutput servoPin(18);
//   ServoMotor vent("vent", 0, 90);
//   vent.bind(servoPin).speed(60);   // turns at 60 degrees a second
class ServoMotor : public Component {
 public:
  explicit ServoMotor(const char* name, int minAngle = 0, int maxAngle = 180);

  // Where the servo points now; it reaches the target at speed().
  State<int> angle;

  void moveTo(int degrees);
  int targetAngle() const { return target_; }
  // Writes (angle - min) / (max - min) to the output, so a ServoOutput spans its pulse range.
  ServoMotor& bind(Output& output);
  // Degrees per second; 0 (the default) jumps straight to the target.
  ServoMotor& speed(float degreesPerSecond);
  ServoMotor& persistent(bool on = true);

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;
  void halt() override { moveTo(angle); }
  void describe(ComponentInfo& info) const override;

 private:
  int min_;
  int max_;
  int target_;
  float speed_ = 0;
  float exact_;
  uint32_t lastMs_ = 0;
  bool ticked_ = false;
};

// A beeper on an Output: a DigitalOutput for an active buzzer, a ToneOutput for a passive one.
//   variable <name>: true while sounding
//   function <name>: beep, double, triple, long, chirp, alarm, off, or a number of beeps
//
//   ToneOutput piezo(25);
//   Buzzer buzzer("buzzer", piezo);
//   buzzer.play("double");
class Buzzer : public Component {
 public:
  Buzzer(const char* name, Output& output);

  State<bool> sounding;

  void beep(uint16_t ms = 100) { play({ms}, false); }
  void beeps(int count);
  // A named pattern; false when the name is unknown. "alarm" repeats until silence().
  bool play(const std::string& pattern);
  // Your own pattern: on and off times in ms, starting with on.
  void play(std::vector<uint16_t> steps, bool repeat);
  void alarm() { play("alarm"); }
  void silence();

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;
  void halt() override { silence(); }
  void describe(ComponentInfo& info) const override;

 private:
  Output& output_;
  std::vector<uint16_t> steps_;
  bool repeat_ = false;
  size_t step_ = 0;
  bool started_ = false;
  uint32_t stepStartMs_ = 0;
};

// An addressable LED strip: a Light with effects.
//   variables <name>, <name>.brightness, <name>.color, <name>.effect
//   function <name>: everything a Light takes, plus an effect name
//
//   NeoPixelStrip pixels(5, 60);   // 60 NeoPixels on GPIO5
//   LedStrip shelf("shelf", pixels);
class LedStrip : public Light {
 public:
  LedStrip(const char* name, PixelOutput& pixels);

  // solid, rainbow, chase, pulse or sparkle.
  Choice effect;

  // Animation frames per second. Default 30.
  LedStrip& fps(uint8_t framesPerSecond);

  void attach(ComponentHost& host) override;
  void loop(uint32_t nowMs) override;
  void describe(ComponentInfo& info) const override;

 protected:
  bool command(const std::string& word, std::string& error) override;

 private:
  void render(uint32_t nowMs);

  PixelOutput& pixels_;
  uint32_t frameMs_ = 33;
  uint32_t lastFrameMs_ = 0;
  bool dirty_ = true;
  uint32_t seed_ = 0x2545f491u;
};

}  // namespace atom

#endif  // ATOM_COMPONENTS_H
