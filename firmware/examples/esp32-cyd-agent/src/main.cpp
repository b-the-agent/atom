// A Cheap Yellow Display that agents run entirely. The firmware draws nothing of its own: the
// whole screen is one generative region, so every tap goes to the agents connected to Atom and
// everything on the panel is what they send. It exposes the hardware for them to drive: the RGB
// LED as a light, the light sensor, and the speaker. See docs/ui.md.
#include <Arduino.h>
#include <Atom.h>
#include <AtomUICYD.h>

#include <cstdio>

namespace {

constexpr uint8_t kPinLedRed = 4;
constexpr uint8_t kPinLedGreen = 16;
constexpr uint8_t kPinLedBlue = 17;
constexpr uint8_t kPinLdr = 34;
constexpr uint8_t kPinSpeaker = 26;

// Shown until an agent sends a screen. Agents replace it, or fill the region with children.
const char kSpec[] = R"json({
  "root": "agent",
  "elements": {
    "agent": {"type": "generative", "props": {"padding": 16,
      "prompt": "This whole screen is yours. Draw anything and answer every tap with a patch.",
      "placeholder": "Waiting for an agent. Connect one to Atom and ask it to use this screen."}}
  }
})json";

// The CYD's RGB LED is active-LOW on three PWM pins (255 = off).
class CydRgbLed : public StatusDisplay {
 public:
  void begin() override {
    pinMode(kPinLedRed, OUTPUT);
    pinMode(kPinLedGreen, OUTPUT);
    pinMode(kPinLedBlue, OUTPUT);
    show(0, 0, 0);
  }
  void show(uint8_t r, uint8_t g, uint8_t b) override {
    analogWrite(kPinLedRed, 255 - r);
    analogWrite(kPinLedGreen, 255 - g);
    analogWrite(kPinLedBlue, 255 - b);
  }
};

CydRgbLed statusLed;
LEDStatus lampLed(RGB_COLOR_WHITE);

Atom device;
CydDisplay display;
Screen screen(display);

Light lamp("lamp");
Sensor<int> ambient("light");

uint32_t lastTouchMs = 0;

}  // namespace

void setup() {
  pinMode(kPinLdr, INPUT);

  lamp.bind(lampLed).persistent();
  ambient.read([] { return 4095 - analogRead(kPinLdr); }).every(1000).minChange(40);
  device.add(lamp).add(ambient);

  // beep [hz] [ms]: plays a tone on the speaker, 2000 Hz for 100 ms by default.
  device.function("beep", [](const String& arg) {
    int hz = 2000;
    int ms = 100;
    sscanf(arg.c_str(), "%d %d", &hz, &ms);
    hz = constrain(hz, 20, 20000);
    ms = constrain(ms, 10, 2000);
    tone(kPinSpeaker, hz, ms);
    return hz;
  });

  std::string error;
  if (!screen.load(kSpec, &error)) Serial.printf("[CYD] spec: %s\n", error.c_str());
  screen.onEvent([](const atom::ui::UiEvent&) { lastTouchMs = millis(); });
  device.add(screen);

  // A downloaded update waits until nobody has touched the screen for five minutes.
  device.setUpdatePolicy(UpdatePolicy::whenIdle(5UL * 60UL * 1000UL));
  device.isIdle([] { return millis() - lastTouchMs >= 1000; });

  device.config().name("esp32-cyd-agent");
  device.begin(statusLed);
}

void loop() { device.loop(); }
