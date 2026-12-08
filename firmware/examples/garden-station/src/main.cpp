// A garden station that shows the SDK's inputs, outputs and automation: soil moisture with
// calibration and smoothing, a rain gauge, a battery, a shed door, a watering valve, a vent servo,
// a buzzer, an LED strip, a rotary dial, timers and triggers. Wire whatever you have.
#include <Arduino.h>
#include <Atom.h>

#ifdef ESP8266
constexpr uint8_t kStatusPin = LED_BUILTIN, kSoilPin = A0, kRainPin = 14, kDoorPin = 12;
constexpr uint8_t kValveOpenPin = 13, kValveClosePin = 15, kVentPin = 4, kBuzzerPin = 5;
constexpr uint8_t kStripPin = 2, kDialA = 0, kDialB = 16;
constexpr Polarity kStatusPolarity = Polarity::ActiveLow;
#else
constexpr uint8_t kStatusPin = 2, kSoilPin = 34, kRainPin = 27, kDoorPin = 14, kBatteryPin = 35;
constexpr uint8_t kValveOpenPin = 25, kValveClosePin = 26, kVentPin = 18, kBuzzerPin = 19;
constexpr uint8_t kStripPin = 5, kDialA = 32, kDialB = 33;
constexpr Polarity kStatusPolarity = Polarity::ActiveHigh;
#endif

Atom device("garden-station");
StatusMonoLed statusLed(kStatusPin, kStatusPolarity);

// Hardware.
Relay valveOpen(kValveOpenPin);
Relay valveClose(kValveClosePin);
ServoOutput ventServo(kVentPin, 500, 2500);
ToneOutput piezo(kBuzzerPin);
NeoPixelStrip pixels(kStripPin, 30);

// Inputs.
Sensor<int> soil("soil", "%");
Counter rain("rain", "mm");
BinarySensor shedDoor("shed-door", kDoorPin);
Battery battery;
Encoder dial("dial", kDialA, kDialB);

// Outputs.
Valve water("water");
ServoMotor vent("vent", 0, 90);
Buzzer buzzer("buzzer", piezo);
LedStrip lights("lights", pixels);

// Settings the console shows as controls: a dropdown and a number.
Choice watering("watering", {"off", "auto", "manual"}, "auto");
State<int> dryBelow("dry-below", 30);
State<bool> needsWater("needs-water");

void setup() {
  // A capacitive probe reads about 2900 dry and 1200 in water; smooth out the noise.
  soil.read([] { return static_cast<int>(analogRead(kSoilPin)); })
      .every(2000)
      .calibrate(2900, 0, 1200, 100)
      .median(5)
      .smooth(0.3)
      .minChange(1)
      .record();
  // A tipping-bucket gauge: 0.2794 mm per tip, totals kept across reboots, rate per hour.
  rain.countPin(kRainPin).perPulse(0.2794).ratePer(3600000).persistent();
  shedDoor.kind("door").publish("garden/shed-door");
#ifndef ESP8266
  battery.read([] { return analogReadMilliVolts(kBatteryPin) * 2 / 1000.0f; }).smooth(0.2).lowAt(20);
#endif

  water.bind(valveOpen, valveClose).travelTime(6000);
  vent.bind(ventServo).speed(30).persistent();
  lights.persistent();
  dial.bind(lights.brightness, 5);

  watering.writable().persistent();
  dryBelow.range(5, 80).writable().persistent();
  needsWater.derive([](int moisture, int threshold) { return moisture < threshold; }, soil.value, dryBelow);

  // Water for 5 minutes once the soil has been dry for 10, unless it is raining.
  device.when(needsWater, "dry-soil").isTrue().forAtLeast(600000).then([] {
    if (watering.get() != "auto" || rain.rate > 0.5f) return;
    water.open();
    device.after(300000, [] { water.close(); });
  });
  // Beep and flash red if the shed is left open for 5 minutes.
  device.when(shedDoor.active).isTrue().forAtLeast(300000).then([] {
    buzzer.play("double");
    lights.effect = "pulse";
    lights.color = Color::Red;
  }).otherwise([] { lights.effect = "solid"; });
  device.when(battery.percent).below(10, 3).publish("garden/battery-critical");

  // Report the station's state every 15 minutes, and save vent changes after the dial settles.
  device.every(900000, [] {
    device.publish("garden/report", {{"soil", soil.get()}, {"rain", rain.total.get()}, {"battery", battery.percent.get()}});
  });
  static auto announce = device.debounce(2000, [] { device.publish("garden/vent", {{"angle", vent.angle.get()}}); });
  vent.angle.onChange([](int) { announce(); });

  device.add(soil).add(rain).add(shedDoor).add(battery).add(dial);
  device.add(water).add(vent).add(buzzer).add(lights);
  device.expose(watering);
  device.expose(dryBelow);
  device.expose(needsWater);
  device.begin(statusLed);
}

void loop() {
  device.loop();
}
