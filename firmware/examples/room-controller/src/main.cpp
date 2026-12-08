// A room controller that shows every part of the SDK's high-level API: a dimmable light that
// mirrors the CYD switch, a fan, a thermostat driving a heater relay, blinds, a wall button, and
// plain states the cloud can set. Wire whatever you have; unconnected pins do no harm.
#include <Arduino.h>
#include <Atom.h>

#include <cmath>

#ifdef ESP8266
constexpr uint8_t kLampPin = 12, kFanPin = 13, kHeaterPin = 14, kBlindsUpPin = 4, kBlindsDownPin = 5;
constexpr uint8_t kButtonPin = 0, kTemperaturePin = A0, kStatusLedPin = LED_BUILTIN;
constexpr Polarity kStatusLedPolarity = Polarity::ActiveLow;
#else
constexpr uint8_t kLampPin = 25, kFanPin = 26, kHeaterPin = 27, kBlindsUpPin = 32, kBlindsDownPin = 33;
constexpr uint8_t kButtonPin = 0, kTemperaturePin = 34, kStatusLedPin = 2;
constexpr Polarity kStatusLedPolarity = Polarity::ActiveHigh;
#endif

Atom device("room-controller");
StatusMonoLed statusLed(kStatusLedPin, kStatusLedPolarity);

// Outputs.
PwmOutput lampPin(kLampPin);
PwmOutput fanPin(kFanPin);
Relay heaterRelay(kHeaterPin);
Relay blindsUp(kBlindsUpPin);
Relay blindsDown(kBlindsDownPin);

// Components: each brings its cloud variables and one remote function.
Light lamp("lamp");
Fan fan("fan");
Sensor<float> temperature("temperature", "°C");
Thermostat thermostat("thermostat", 21.0f);
Cover blinds("blinds");
Button wallButton("wall-button", kButtonPin);

// Plain states: `away` can be set from the cloud and survives a reboot.
State<bool> away("away", false);
State<int> occupancy("occupancy", 0);

float readCelsius() {
  // A TMP36 on an ADC pin: 10 mV per degree, 500 mV at 0 °C.
#ifdef ESP8266
  const float volts = analogRead(kTemperaturePin) * 1.0f / 1023.0f;
#else
  const float volts = analogReadMilliVolts(kTemperaturePin) / 1000.0f;
#endif
  return (volts - 0.5f) * 100.0f;
}

void setup() {
  // The lamp mirrors the CYD switch and can be dimmed or recolored remotely:
  //   atom call room-controller lamp "40% warm"
  lamp.bind(lampPin).follow("switch/state").persistent();

  // The fan runs faster the warmer the room gets, from off at 24 °C to full at 30 °C.
  fan.bind(fanPin);
  fan.level.follow(temperature.value, [](float c) {
    return std::isnan(c) ? 0 : static_cast<int>(constrain((c - 24.0f) * 100.0f / 6.0f, 0.0f, 100.0f));
  });
  fan.power.follow(fan.level, [](int speed) { return speed > 0; });

  temperature.read(readCelsius).every(10000).minChange(0.2).record();

  // The thermostat reads the sensor and switches the heater. Away mode lowers the target.
  thermostat.temperature.follow(temperature.value);
  thermostat.heating.bind(heaterRelay);
  thermostat.hysteresis(0.6f).persistent();
  away.writable().persistent().onChange([](bool isAway) {
    thermostat.target = isAway ? 16.0f : 21.0f;
  });

  // Blinds on two relays, 18 s from closed to open.
  blinds.bind(blindsUp, blindsDown).travelTime(18000);

  // The wall button: click toggles the lamp, double click opens or closes the blinds, holding it
  // 3 s opens the setup portal. Each gesture is also published as wall-button/gesture.
  wallButton.onClick([] { lamp.toggle(); })
      .onDoubleClick([] { blinds.position > 50 ? blinds.close() : blinds.open(); })
      .onHold(3000, [] { device.startSetupPortal(); })
      .publish("wall-button/gesture");

  device.add(lamp).add(fan).add(temperature).add(thermostat).add(blinds).add(wallButton);
  device.expose(away);

  // Typed events and functions: the argument arrives converted, or the caller gets an error.
  device.expose(occupancy).publish("room/occupancy", "people");
  device.subscribe<int>("door/count", "people", [](int people) { occupancy = people; });
  device.function<bool>("lights-out", [](bool on) {
    lamp.set(!on);
    if (on) blinds.close();
    return on ? 1 : 0;
  });
  device.subscribe("room/scene", [](const Event& event) {
    if (event["name"].as<String>() == "movie") {
      lamp.brightness = 10;
      lamp.color = Color::WarmWhite;
      blinds.close();
    }
  });
  device.onConnected([] {
    device.publish("room/online", {{"firmware", device.options().firmwareVersion}, {"heap", ESP.getFreeHeap()}});
  });

  device.config().syncInterval(1000);
  device.begin(statusLed);
}

void loop() {
  device.loop();
}
