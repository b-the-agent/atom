#include <Arduino.h>
#include <DeviceOS.h>

namespace {

// ESP32-2432S028R (Cheap Yellow Display) hardware pins.
constexpr uint8_t kPinLedRed = 4;
constexpr uint8_t kPinLedGreen = 16;
constexpr uint8_t kPinLedBlue = 17;
constexpr uint8_t kPinLdr = 34;
constexpr uint8_t kPinBootButton = 0;

constexpr uint32_t kLongPressMs = 3000;
constexpr uint32_t kDebounceMs = 40;
constexpr uint32_t kTelemetryIntervalMs = 15000;
constexpr uint32_t kSensorSampleIntervalMs = 500;

DeviceOS device;

int lightLevel = 0;
String ledState = "off";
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

// CYD RGB LED is active-LOW (255 = off, 0 = full brightness).
void applyRgbHardware(uint8_t r, uint8_t g, uint8_t b) {
  analogWrite(kPinLedRed, 255 - r);
  analogWrite(kPinLedGreen, 255 - g);
  analogWrite(kPinLedBlue, 255 - b);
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
  if (arg == "yellow") {
    r = 255; g = 255; b = 0; normalized = "yellow";
    return true;
  }
  if (arg == "magenta" || arg == "purple") {
    r = 255; g = 0; b = 255; normalized = "magenta";
    return true;
  }
  if (arg == "white" || arg == "on" || arg == "1") {
    r = 255; g = 255; b = 255; normalized = "white";
    return true;
  }

  // Parse "r,g,b" format (0-255 each).
  const int c1 = arg.indexOf(',');
  const int c2 = (c1 >= 0) ? arg.indexOf(',', c1 + 1) : -1;
  if (c1 > 0 && c2 > c1 + 1 && c2 + 1 < static_cast<int>(arg.length())) {
    const int pr = constrain(arg.substring(0, c1).toInt(), 0, 255);
    const int pg = constrain(arg.substring(c1 + 1, c2).toInt(), 0, 255);
    const int pb = constrain(arg.substring(c2 + 1).toInt(), 0, 255);
    r = static_cast<uint8_t>(pr);
    g = static_cast<uint8_t>(pg);
    b = static_cast<uint8_t>(pb);
    normalized = String(pr) + "," + String(pg) + "," + String(pb);
    return true;
  }

  return false;
}

int setLedColor(const String& arg) {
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
  applyRgbHardware(curR, curG, curB);
  device.setVariable("led_state", ledState);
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
    setLedColor("magenta");
    device.startSetupPortal();
  }
}

}  // namespace

void setup() {
  Serial.begin(115200);
  delay(200);
  Serial.println(F("\n[CYD] Booting ESP32-2432S028R DeviceOS Example..."));

  pinMode(kPinLedRed, OUTPUT);
  pinMode(kPinLedGreen, OUTPUT);
  pinMode(kPinLedBlue, OUTPUT);
  pinMode(kPinLdr, INPUT);
  pinMode(kPinBootButton, INPUT_PULLUP);
  applyRgbHardware(0, 0, 0);

  // Live cloud variables (synced on device.hello + periodic interval).
  device.variable("light", &lightLevel);
  device.variable("led_state", &ledState);
  device.variable("rssi", []() -> DeviceOSValue {
    return DeviceOSValue(static_cast<int>(device.wifi().rssi()));
  });
  device.variable("free_heap", []() -> DeviceOSValue {
    return DeviceOSValue(static_cast<uint32_t>(ESP.getFreeHeap()));
  });
  device.variable("uptime_s", []() -> DeviceOSValue {
    return DeviceOSValue(static_cast<uint32_t>(millis() / 1000));
  });

  // Remote functions callable from the DeviceOS dashboard / REST API / SDK.
  device.function("rgb", [](const String& arg) -> int {
    Serial.print(F("[CYD] fn rgb("));
    Serial.print(arg);
    Serial.println(')');
    return setLedColor(arg);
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
  device.subscribe("cyd/", [](const DeviceOSEvent& ev) {
    Serial.printf("[CYD] Event %s: %s\n", ev.name.c_str(), ev.data.c_str());
    if (ev.name == "cyd/led") {
      setLedColor(String(ev.data.c_str()));
    }
  });

  device.onConnected([]() {
    Serial.println(F("[CYD] Connected to DeviceOS Cloud!"));
    setLedColor("green");
    device.publish("cyd/online", "ready");
  });

  device.onDisconnected([]() {
    Serial.println(F("[CYD] Disconnected from DeviceOS Cloud."));
    setLedColor("red");
  });

  DeviceOSOptions opts;
  opts.firmwareVersion = "1.0.0-cyd";
  opts.defaultDeviceName = "esp32-cyd";
  opts.autoStartPortalIfUnconfigured = true;
  opts.enableSerialCli = true;
  opts.variableSyncIntervalMs = 5000;
  device.begin(opts);

  if (device.isPortalActive()) {
    setLedColor("blue");
  }
}

void loop() {
  device.loop();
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
                     ",\"led\":\"" + ledState + "\"}";
    device.publish("cyd/telemetry", payload);
  }
}
