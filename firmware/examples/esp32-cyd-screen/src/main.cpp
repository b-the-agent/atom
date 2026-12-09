// A Cheap Yellow Display whose screen Atom and agents can drive. The sketch carries a spec with
// two tabs: Home, whose controls work offline, and Agent, a generative region a connected agent
// fills while you tap through it. Atom can replace or patch any of it; see docs/ui.md.
#include <Arduino.h>
#include <Atom.h>
#include <AtomUICYD.h>

namespace {

constexpr uint8_t kPinLedRed = 4;
constexpr uint8_t kPinLedGreen = 16;
constexpr uint8_t kPinLedBlue = 17;
constexpr uint8_t kPinLdr = 34;

const char kSpec[] = R"json({
  "root": "app",
  "state": {"tab": "home"},
  "elements": {
    "app": {"type": "column", "props": {"padding": 8, "gap": 6}, "children": ["tabs", "pages"]},
    "tabs": {"type": "segmented", "props": {"value": {"$bind": "/tab"}, "options": [
      {"value": "home", "label": "Home"}, {"value": "agent", "label": "Agent"}]}},
    "pages": {"type": "pages", "props": {"active": {"$state": "/tab"}, "grow": 1}, "children": ["home", "agent"]},

    "home": {"type": "column", "props": {"gap": 4}, "children": ["stats", "lamp", "brightness"]},
    "stats": {"type": "grid", "props": {"columns": 2}, "children": ["ambient", "uptime"]},
    "ambient": {"type": "stat", "props": {"variant": "card", "padding": [6, 10], "icon": "sun",
      "label": "Light", "value": {"$state": "/light"}}},
    "uptime": {"type": "stat", "props": {"variant": "card", "padding": [6, 10], "icon": "clock",
      "label": "Uptime", "value": {"$state": "/uptime_m"}, "unit": "min"}},
    "lamp": {"type": "toggle", "props": {"label": "Lamp", "value": {"$bind": "/lamp"}}},
    "brightness": {"type": "slider", "props": {"label": "Brightness", "unit": "%",
      "value": {"$bind": "/lamp.brightness"}}},

    "agent": {"type": "generative", "props": {"placeholder": "Connect an agent to Atom and ask it to use this screen."}}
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
State<int> uptimeMinutes("uptime_m");

uint32_t lastTouchMs = 0;

}  // namespace

void setup() {
  pinMode(kPinLdr, INPUT);

  // The lamp is the RGB LED: on, off and dimmed from the screen, the console or an agent.
  lamp.bind(lampLed).persistent();
  ambient.read([] { return 4095 - analogRead(kPinLdr); }).every(1000).minChange(40);
  device.add(lamp).add(ambient);
  device.expose(uptimeMinutes);
  device.every(60000, [] { uptimeMinutes = static_cast<int>(millis() / 60000); });

  std::string error;
  if (!screen.load(kSpec, &error)) Serial.printf("[CYD] spec: %s\n", error.c_str());
  screen.onEvent([](const atom::ui::UiEvent& ev) {
    lastTouchMs = millis();
    Serial.printf("[CYD] %s %s %s\n", ev.element.c_str(), ev.event.c_str(), ev.value.toText().c_str());
  });
  device.add(screen);

  // A downloaded update waits until the screen has been left alone for five minutes.
  device.setUpdatePolicy(UpdatePolicy::whenIdle(5UL * 60UL * 1000UL));
  device.isIdle([] { return millis() - lastTouchMs >= 1000; });

  device.config().name("esp32-cyd-screen");
  device.begin(statusLed);
}

void loop() { device.loop(); }
