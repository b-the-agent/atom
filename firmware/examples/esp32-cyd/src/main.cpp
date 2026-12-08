#include <Arduino.h>
#include <Atom.h>
#include <SPI.h>
#include <TFT_eSPI.h>
#include <XPT2046_Touchscreen.h>

#ifndef FIRMWARE_VERSION
#define FIRMWARE_VERSION "0.2.1"
#endif

#ifndef ATOM_SERVER_URL
#define ATOM_SERVER_URL "https://atom.raygen.dev"
#endif

namespace {

// ESP32-2432S028R (Cheap Yellow Display) hardware pins.
constexpr uint8_t kPinLedRed = 4;
constexpr uint8_t kPinLedGreen = 16;
constexpr uint8_t kPinLedBlue = 17;
constexpr uint8_t kPinTftBacklight = 21;
constexpr uint8_t kPinLdr = 34;
constexpr uint8_t kPinBootButton = 0;

// XPT2046 resistive touchscreen on VSPI.
constexpr uint8_t kPinTouchClk = 25;
constexpr uint8_t kPinTouchMiso = 39;
constexpr uint8_t kPinTouchMosi = 32;
constexpr uint8_t kPinTouchCs = 33;
constexpr uint8_t kPinTouchIrq = 36;
constexpr int16_t kTouchMinPressure = 200;

constexpr uint32_t kLongPressMs = 3000;
constexpr uint32_t kDebounceMs = 40;
constexpr uint32_t kTelemetryIntervalMs = 15000;
constexpr uint32_t kSensorSampleIntervalMs = 500;
// A downloaded update installs on a tap, or after this long without one.
constexpr uint32_t kUpdateIdleMs = 5UL * 60UL * 1000UL;
constexpr uint32_t kTouchIdleMs = 1000;

// The CYD's RGB LED is active-LOW on three PWM pins (255 = off), so it gets its own display.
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
// Once online the LED mirrors the display color; the system still shows connection trouble.
LEDStatus ledColor(RGB_COLOR_BLACK);

Atom device;
TFT_eSPI tft;
SPIClass touchSpi(VSPI);
XPT2046_Touchscreen ts(kPinTouchCs, kPinTouchIrq);

int lightLevel = 0;
String ledState = "off";
String displayColor = "#000000";
uint8_t curR = 0;
uint8_t curG = 0;
uint8_t curB = 0;

// Non-blocking blink & deferred reboot state.
int blinkRemaining = 0;
bool blinkPhaseOn = false;
uint32_t nextBlinkAtMs = 0;
uint32_t pendingRebootAtMs = 0;

// BOOT button state machine.
bool buttonPressed = false;
bool longPressHandled = false;
uint32_t buttonDownAtMs = 0;
uint32_t lastButtonChangeMs = 0;

uint32_t lastTelemetryMs = 0;
uint32_t lastSensorSampleMs = 0;

// Touch activity, which keeps a staged update from installing.
bool touchWasDown = false;
uint32_t lastTouchMs = 0;
String readyVersion;

String formatHexColor(uint8_t r, uint8_t g, uint8_t b) {
  char buf[8];
  snprintf(buf, sizeof(buf), "#%02x%02x%02x", r, g, b);
  return String(buf);
}

int hexNibble(char c) {
  if (c >= '0' && c <= '9') return c - '0';
  if (c >= 'a' && c <= 'f') return 10 + (c - 'a');
  if (c >= 'A' && c <= 'F') return 10 + (c - 'A');
  return -1;
}

bool parseHexByte(const String& s, int offset, uint8_t& out) {
  const int hi = hexNibble(s[offset]);
  const int lo = hexNibble(s[offset + 1]);
  if (hi < 0 || lo < 0) {
    return false;
  }
  out = static_cast<uint8_t>((hi << 4) | lo);
  return true;
}

bool parseUint8Decimal(const String& raw, int& out) {
  String s = raw;
  s.trim();
  if (s.length() == 0) {
    return false;
  }
  for (size_t i = 0; i < s.length(); ++i) {
    if (s[i] < '0' || s[i] > '9') {
      return false;
    }
  }
  out = constrain(s.toInt(), 0, 255);
  return true;
}

void drawUpdateBanner() {
  tft.fillRect(0, 212, 320, 28, TFT_BLACK);
  tft.setTextDatum(MC_DATUM);
  tft.setTextColor(TFT_WHITE, TFT_BLACK);
  tft.drawString("Update v" + readyVersion + " ready, tap to install", 160, 226, 2);
}

void applyRgbHardware(uint8_t r, uint8_t g, uint8_t b) {
  ledColor.setColor((static_cast<uint32_t>(r) << 16) | (static_cast<uint32_t>(g) << 8) | b);
  tft.fillScreen(tft.color565(r, g, b));
  if (device.updateReady() && readyVersion.length() > 0) {
    drawUpdateBanner();
  }
}

bool parseRgbColor(const String& rawArg, uint8_t& r, uint8_t& g, uint8_t& b, String& normalized) {
  String arg = rawArg;
  arg.trim();
  arg.toLowerCase();

  if (arg == "off" || arg == "black" || arg == "0") {
    r = 0; g = 0; b = 0; normalized = "off";
    return true;
  }
  if (arg == "red") {
    r = 255; g = 0; b = 0; normalized = "red";
    return true;
  }
  if (arg == "green") {
    r = 0; g = 255; b = 0; normalized = "green";
    return true;
  }
  if (arg == "blue") {
    r = 0; g = 0; b = 255; normalized = "blue";
    return true;
  }
  if (arg == "cyan") {
    r = 0; g = 255; b = 255; normalized = "cyan";
    return true;
  }
  if (arg == "magenta") {
    r = 255; g = 0; b = 255; normalized = "magenta";
    return true;
  }
  if (arg == "yellow") {
    r = 255; g = 255; b = 0; normalized = "yellow";
    return true;
  }
  if (arg == "white" || arg == "on" || arg == "1") {
    r = 255; g = 255; b = 255; normalized = "white";
    return true;
  }
  if (arg == "orange") {
    r = 255; g = 165; b = 0; normalized = "orange";
    return true;
  }
  if (arg == "purple") {
    r = 128; g = 0; b = 128; normalized = "purple";
    return true;
  }
  if (arg == "pink") {
    r = 255; g = 105; b = 180; normalized = "pink";
    return true;
  }

  // Parse hex colors: "#rrggbb" or "rrggbb".
  String hex = arg;
  if (hex.startsWith("#")) {
    hex.remove(0, 1);
  }
  if (hex.length() == 6) {
    uint8_t hr = 0, hg = 0, hb = 0;
    if (parseHexByte(hex, 0, hr) && parseHexByte(hex, 2, hg) && parseHexByte(hex, 4, hb)) {
      r = hr;
      g = hg;
      b = hb;
      normalized = formatHexColor(r, g, b);
      return true;
    }
  }

  // Parse "r,g,b" format (0-255 each; binary 0/1 triples like "1,0,1" scale 1 -> 255).
  const int c1 = arg.indexOf(',');
  const int c2 = (c1 >= 0) ? arg.indexOf(',', c1 + 1) : -1;
  if (c1 > 0 && c2 > c1 + 1 && c2 + 1 < static_cast<int>(arg.length()) &&
      arg.indexOf(',', c2 + 1) < 0) {
    int pr = 0, pg = 0, pb = 0;
    if (parseUint8Decimal(arg.substring(0, c1), pr) &&
        parseUint8Decimal(arg.substring(c1 + 1, c2), pg) &&
        parseUint8Decimal(arg.substring(c2 + 1), pb)) {
      if (pr <= 1 && pg <= 1 && pb <= 1) {
        pr *= 255;
        pg *= 255;
        pb *= 255;
      }
      r = static_cast<uint8_t>(pr);
      g = static_cast<uint8_t>(pg);
      b = static_cast<uint8_t>(pb);
      normalized = String(pr) + "," + String(pg) + "," + String(pb);
      return true;
    }
  }

  return false;
}

int setRgbColor(const String& arg) {
  uint8_t r = 0, g = 0, b = 0;
  String normalized;
  if (!parseRgbColor(arg, r, g, b, normalized)) {
    return -1;
  }
  blinkRemaining = 0;
  curR = r;
  curG = g;
  curB = b;
  ledState = normalized;
  displayColor = formatHexColor(curR, curG, curB);
  applyRgbHardware(curR, curG, curB);
  device.setVariable("led_state", ledState);
  device.setVariable("display_color", displayColor);
  return 1;
}

void updateBlink() {
  if (blinkRemaining <= 0) {
    return;
  }
  const uint32_t now = millis();
  if (static_cast<int32_t>(now - nextBlinkAtMs) < 0) {
    return;
  }
  nextBlinkAtMs = now + 200;
  if (blinkPhaseOn) {
    applyRgbHardware(0, 0, 0);
    blinkPhaseOn = false;
    --blinkRemaining;
    if (blinkRemaining == 0) {
      applyRgbHardware(curR, curG, curB);
    }
  } else {
    const uint8_t br = (curR || curG || curB) ? curR : 0;
    const uint8_t bg = (curR || curG || curB) ? curG : 255;
    const uint8_t bb = (curR || curG || curB) ? curB : 255;
    applyRgbHardware(br, bg, bb);
    blinkPhaseOn = true;
  }
}

// A tap installs a staged update; any touch counts as activity.
void updateTouch() {
  if (!ts.touched() || ts.getPoint().z < kTouchMinPressure) {
    touchWasDown = false;
    return;
  }
  lastTouchMs = millis();
  if (!touchWasDown && device.updateReady()) {
    Serial.println(F("[CYD] Tap -> installing update"));
    device.applyUpdate();
  }
  touchWasDown = true;
}

void updateBootButton() {
  const uint32_t now = millis();
  const bool isDown = (digitalRead(kPinBootButton) == LOW);

  if (isDown != buttonPressed && (now - lastButtonChangeMs) >= kDebounceMs) {
    lastButtonChangeMs = now;
    buttonPressed = isDown;

    if (buttonPressed) {
      buttonDownAtMs = now;
      longPressHandled = false;
    } else if (!longPressHandled) {
      Serial.println(F("[CYD] BOOT short-press -> publishing cyd/button"));
      device.publish("cyd/button", "short_press");
      blinkRemaining = 1;
      blinkPhaseOn = false;
      nextBlinkAtMs = now;
    }
  }

  if (buttonPressed && !longPressHandled && (now - buttonDownAtMs) >= kLongPressMs) {
    longPressHandled = true;
    Serial.println(F("[CYD] BOOT long-press (3s) -> launching Wi-Fi Captive Portal"));
    setRgbColor("magenta");
    device.startSetupPortal();
  }
}

}  // namespace

void setup() {
  Serial.begin(115200);
  delay(200);
  Serial.println(F("\n[CYD] Booting ESP32-2432S028R Atom Example..."));

  pinMode(kPinTftBacklight, OUTPUT);
  pinMode(kPinLdr, INPUT);
  pinMode(kPinBootButton, INPUT_PULLUP);
  digitalWrite(kPinTftBacklight, HIGH);

  tft.init();
  tft.setRotation(1);
  tft.fillScreen(TFT_BLACK);

  touchSpi.begin(kPinTouchClk, kPinTouchMiso, kPinTouchMosi, kPinTouchCs);
  ts.begin(touchSpi);
  ts.setRotation(1);
  applyRgbHardware(0, 0, 0);
  ledColor.setActive(true);

  // Live cloud variables (synced on device.hello + periodic interval).
  device.variable("light", &lightLevel);
  device.variable("led_state", &ledState);
  device.variable("display_color", &displayColor);
  device.variable("rssi", []() -> AtomValue {
    return AtomValue(static_cast<int>(device.wifi().rssi()));
  });
  device.variable("free_heap", []() -> AtomValue {
    return AtomValue(static_cast<uint32_t>(ESP.getFreeHeap()));
  });
  device.variable("uptime_s", []() -> AtomValue {
    return AtomValue(static_cast<uint32_t>(millis() / 1000));
  });

  // Remote functions callable from the Atom console / REST API / SDK.
  device.function("rgb", [](const String& arg) -> int {
    Serial.print(F("[CYD] fn rgb("));
    Serial.print(arg);
    Serial.println(')');
    return setRgbColor(arg);
  });

  device.function("blink", [](const String& arg) -> int {
    int count = arg.toInt();
    if (count <= 0) count = 3;
    if (count > 20) count = 20;
    Serial.printf("[CYD] fn blink(%d)\n", count);
    blinkRemaining = count;
    blinkPhaseOn = false;
    nextBlinkAtMs = millis();
    return count;
  });

  device.function("reboot", [](const String& arg) -> int {
    (void)arg;
    Serial.println(F("[CYD] fn reboot() scheduled in 500ms"));
    pendingRebootAtMs = millis() + 500;
    return 1;
  });

  // Subscribe to global Event Bus prefix "cyd/".
  device.subscribe("cyd/", [](const AtomEvent& ev) {
    Serial.printf("[CYD] Event %s: %s\n", ev.name.c_str(), ev.data.c_str());
    if (ev.name == "cyd/led" || ev.name == "cyd/rgb") {
      setRgbColor(String(ev.data.c_str()));
    }
  });

  device.onConnected([]() {
    Serial.println(F("[CYD] Connected to Atom!"));
    setRgbColor("green");
    device.publish("cyd/online", "ready");
  });

  device.onDisconnected([]() {
    Serial.println(F("[CYD] Disconnected from Atom."));
    setRgbColor("red");
  });

  device.onOtaProgress([](const AtomOtaProgress& p) {
    Serial.printf(
        "[CYD] OTA #%lld (v%s): %s %d%% %s\n",
        static_cast<long long>(p.deploymentId),
        p.version.c_str(),
        p.status.c_str(),
        p.progress,
        p.error.c_str());
  });

  // Updates download in the background and wait: tap the banner, or leave the screen alone
  // for 5 minutes, to install.
  device.setUpdatePolicy(UpdatePolicy::whenIdle(kUpdateIdleMs));
  device.isIdle([]() { return millis() - lastTouchMs >= kTouchIdleMs; });
  device.onUpdateReady([](const UpdateOffer& offer) {
    readyVersion = offer.version.c_str();
    drawUpdateBanner();
  });

  AtomOptions opts;
  opts.firmwareVersion = FIRMWARE_VERSION;
  opts.defaultServerUrl = ATOM_SERVER_URL;
  opts.defaultDeviceName = "esp32-cyd";
  opts.autoStartPortalIfUnconfigured = true;
  opts.enableSerialCli = true;
  opts.enableOta = true;
  opts.variableSyncIntervalMs = 5000;
  device.begin(statusLed, opts);

  if (device.isPortalActive()) {
    setRgbColor("blue");
  }
}

void loop() {
  device.loop();
  updateTouch();
  updateBootButton();
  updateBlink();

  const uint32_t now = millis();

  if (pendingRebootAtMs != 0 && static_cast<int32_t>(now - pendingRebootAtMs) >= 0) {
    device.wifi().reboot();
  }

  if (now - lastSensorSampleMs >= kSensorSampleIntervalMs) {
    lastSensorSampleMs = now;
    lightLevel = analogRead(kPinLdr);
  }

  if (device.isConnected() && (now - lastTelemetryMs >= kTelemetryIntervalMs)) {
    lastTelemetryMs = now;
    String payload = "{\"light\":" + String(lightLevel) +
                     ",\"rssi\":" + String(device.wifi().rssi()) +
                     ",\"free_heap\":" + String(ESP.getFreeHeap()) +
                     ",\"uptime_s\":" + String(now / 1000) +
                     ",\"led\":\"" + ledState +
                     "\",\"display_color\":\"" + displayColor + "\"}";
    device.publish("cyd/telemetry", payload);
  }
}
