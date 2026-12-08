#include <Arduino.h>
#include <ArduinoJson.h>
#include <DeviceOS.h>
#include <SPI.h>
#include <TFT_eSPI.h>
#include <XPT2046_Touchscreen.h>

#ifndef FIRMWARE_VERSION
#define FIRMWARE_VERSION "0.3.0"
#endif

namespace {

// ESP32-2432S028R (Cheap Yellow Display) hardware pins.
constexpr uint8_t kPinLedRed = 4;
constexpr uint8_t kPinLedGreen = 16;
constexpr uint8_t kPinLedBlue = 17;
constexpr uint8_t kPinTftBacklight = 21;
constexpr uint8_t kPinBootButton = 0;

// XPT2046 resistive touchscreen on VSPI.
constexpr uint8_t kPinTouchClk = 25;
constexpr uint8_t kPinTouchMiso = 39;
constexpr uint8_t kPinTouchMosi = 32;
constexpr uint8_t kPinTouchCs = 33;
constexpr uint8_t kPinTouchIrq = 36;

constexpr uint32_t kLongPressMs = 3000;
constexpr uint32_t kButtonDebounceMs = 40;
constexpr uint32_t kTouchDebounceMs = 350;
constexpr int16_t kTouchMinPressure = 200;

constexpr int16_t kScreenW = 320;
constexpr int16_t kScreenH = 240;

DeviceOS device;
TFT_eSPI tft;
SPIClass touchSpi(VSPI);
XPT2046_Touchscreen ts(kPinTouchCs, kPinTouchIrq);

bool isOn = false;
String stateStr = "off";
bool otaScreenActive = false;
uint32_t pendingRebootAtMs = 0;

// Touchscreen state machine (tap-and-release with debounce).
bool touchWasDown = false;
uint32_t lastTouchToggleMs = 0;

// BOOT button state machine.
bool buttonPressed = false;
bool longPressHandled = false;
uint32_t buttonDownAtMs = 0;
uint32_t lastButtonChangeMs = 0;

// CYD RGB LED is active-LOW (255 = off, 0 = full brightness).
void setRgbLed(uint8_t r, uint8_t g, uint8_t b) {
  analogWrite(kPinLedRed, 255 - r);
  analogWrite(kPinLedGreen, 255 - g);
  analogWrite(kPinLedBlue, 255 - b);
}

void applyLedForSwitch() {
  if (isOn) {
    setRgbLed(255, 200, 50);  // Warm amber/white glow.
  } else {
    setRgbLed(0, 0, 0);
  }
}

void drawStatusDot() {
  if (otaScreenActive) {
    return;
  }

  uint16_t dotColor = tft.color565(239, 68, 68);  // Offline red.
  if (device.isConnected()) {
    dotColor = tft.color565(34, 197, 94);  // Connected green.
  } else if (device.isPortalActive()) {
    dotColor = tft.color565(59, 130, 246);  // Setup portal blue.
  } else if (device.isWiFiConnected()) {
    dotColor = tft.color565(245, 158, 11);  // Wi-Fi up, WS connecting amber.
  }

  const uint16_t ringColor = isOn ? tft.color565(180, 120, 10) : tft.color565(75, 80, 98);
  const int16_t cx = kScreenW - 22;
  const int16_t cy = 22;
  tft.fillCircle(cx, cy, 8, ringColor);
  tft.fillCircle(cx, cy, 6, dotColor);
}

void drawPowerGlyph(int16_t cx, int16_t cy, uint16_t fg, uint16_t bg) {
  // Simple clean power ring + vertical bar.
  tft.fillCircle(cx, cy, 22, fg);
  tft.fillCircle(cx, cy, 16, bg);
  tft.fillRect(cx - 8, cy - 24, 16, 14, bg);
  tft.fillRoundRect(cx - 3, cy - 26, 6, 22, 3, fg);
}

void drawSwitchScreen() {
  otaScreenActive = false;

  if (isOn) {
    const uint16_t bg = tft.color565(250, 204, 21);       // Warm amber/gold.
    const uint16_t cardBg = tft.color565(254, 240, 138);  // Soft glowing card.
    const uint16_t cardBorder = tft.color565(202, 138, 4);
    const uint16_t inkDark = tft.color565(28, 25, 23);
    const uint16_t inkSub = tft.color565(113, 63, 18);

    tft.fillScreen(bg);
    tft.fillRoundRect(24, 24, kScreenW - 48, kScreenH - 48, 18, cardBg);
    tft.drawRoundRect(24, 24, kScreenW - 48, kScreenH - 48, 18, cardBorder);
    tft.drawRoundRect(25, 25, kScreenW - 50, kScreenH - 50, 17, cardBorder);

    drawPowerGlyph(kScreenW / 2, 82, inkDark, cardBg);

    tft.setTextDatum(MC_DATUM);
    tft.setTextColor(inkDark, cardBg);
    tft.drawString("LIGHT ON", kScreenW / 2, 142, 4);

    tft.setTextColor(inkSub, cardBg);
    tft.drawString("TAP TO TURN OFF", kScreenW / 2, 178, 2);
  } else {
    const uint16_t bg = tft.color565(18, 18, 24);        // Deep charcoal.
    const uint16_t cardBg = tft.color565(28, 28, 38);    // Elevated dark card.
    const uint16_t cardBorder = tft.color565(75, 80, 98);
    const uint16_t inkLight = tft.color565(241, 245, 249);
    const uint16_t inkMuted = tft.color565(148, 163, 184);

    tft.fillScreen(bg);
    tft.fillRoundRect(24, 24, kScreenW - 48, kScreenH - 48, 18, cardBg);
    tft.drawRoundRect(24, 24, kScreenW - 48, kScreenH - 48, 18, cardBorder);
    tft.drawRoundRect(25, 25, kScreenW - 50, kScreenH - 50, 17, cardBorder);

    drawPowerGlyph(kScreenW / 2, 82, inkMuted, cardBg);

    tft.setTextDatum(MC_DATUM);
    tft.setTextColor(inkLight, cardBg);
    tft.drawString("LIGHT OFF", kScreenW / 2, 142, 4);

    tft.setTextColor(inkMuted, cardBg);
    tft.drawString("TAP TO TURN ON", kScreenW / 2, 178, 2);
  }

  drawStatusDot();
}

void drawOtaProgressScreen(const DeviceOSOtaProgress& p) {
  const uint16_t bg = tft.color565(15, 23, 42);
  const uint16_t barTrack = tft.color565(51, 65, 85);
  const uint16_t barFill = (p.status == "failed")
                               ? tft.color565(239, 68, 68)
                               : tft.color565(56, 189, 248);
  const uint16_t inkLight = tft.color565(248, 250, 252);
  const uint16_t inkMuted = tft.color565(148, 163, 184);

  if (!otaScreenActive) {
    otaScreenActive = true;
    tft.fillScreen(bg);
    tft.setTextDatum(MC_DATUM);
    tft.setTextColor(inkLight, bg);
    tft.drawString("OTA UPDATE", kScreenW / 2, 54, 4);
  }

  // Clear dynamic text and progress regions.
  tft.fillRect(20, 82, kScreenW - 40, 30, bg);
  tft.setTextDatum(MC_DATUM);
  tft.setTextColor(inkMuted, bg);
  String subtitle = "v" + String(p.version.c_str()) + "  " + String(p.status.c_str());
  tft.drawString(subtitle, kScreenW / 2, 96, 2);

  // Progress bar.
  constexpr int16_t barX = 36;
  constexpr int16_t barY = 128;
  constexpr int16_t barW = kScreenW - 72;
  constexpr int16_t barH = 22;
  const int pct = constrain(p.progress, 0, 100);
  const int16_t fillW = static_cast<int16_t>((barW - 4) * pct / 100);

  tft.fillRoundRect(barX, barY, barW, barH, 8, barTrack);
  if (fillW > 0) {
    tft.fillRoundRect(barX + 2, barY + 2, fillW, barH - 4, 6, barFill);
  }

  tft.fillRect(20, 162, kScreenW - 40, 56, bg);
  tft.setTextColor(inkLight, bg);
  tft.drawString(String(pct) + "%", kScreenW / 2, 178, 4);

  if (!p.error.empty()) {
    tft.setTextColor(tft.color565(248, 113, 113), bg);
    tft.drawString(String(p.error.c_str()), kScreenW / 2, 206, 2);
  }
}

void setSwitchState(bool nextOn, const char* source) {
  isOn = nextOn;
  stateStr = isOn ? "on" : "off";

  applyLedForSwitch();
  drawSwitchScreen();

  device.setVariable("state", stateStr);
  device.setVariable("is_on", isOn);

  String payload = "{\"state\":\"" + stateStr + "\",\"source\":\"" + String(source) + "\"}";
  device.publish("switch/state", payload);
  Serial.printf("[CYD-SWITCH] state=%s source=%s\n", stateStr.c_str(), source);
}

// Parses "on"/"1"/"true", "off"/"0"/"false", or "toggle" (plain text or JSON {"state":...}).
// Returns 1 -> ON, 0 -> OFF, 2 -> TOGGLE, -1 -> invalid.
int parseSwitchCommand(const String& raw) {
  String s = raw;
  s.trim();

  if (s.startsWith("{")) {
    JsonDocument doc;
    if (deserializeJson(doc, s) == DeserializationError::Ok) {
      if (doc["state"].is<const char*>()) {
        s = String(doc["state"].as<const char*>());
        s.trim();
      } else if (doc["state"].is<bool>()) {
        return doc["state"].as<bool>() ? 1 : 0;
      } else if (doc["is_on"].is<bool>()) {
        return doc["is_on"].as<bool>() ? 1 : 0;
      }
    }
  }

  s.toLowerCase();
  if (s == "on" || s == "1" || s == "true") {
    return 1;
  }
  if (s == "off" || s == "0" || s == "false") {
    return 0;
  }
  if (s == "toggle") {
    return 2;
  }
  return -1;
}

void updateTouchscreen() {
  const uint32_t now = millis();
  const bool touched = ts.touched();

  if (!touched) {
    touchWasDown = false;
    return;
  }

  const TS_Point p = ts.getPoint();
  if (p.z < kTouchMinPressure) {
    return;
  }

  if (!touchWasDown && (now - lastTouchToggleMs) >= kTouchDebounceMs) {
    touchWasDown = true;
    lastTouchToggleMs = now;
    setSwitchState(!isOn, "touch");
  }
}

void updateBootButton() {
  const uint32_t now = millis();
  const bool isDown = (digitalRead(kPinBootButton) == LOW);

  if (isDown != buttonPressed && (now - lastButtonChangeMs) >= kButtonDebounceMs) {
    lastButtonChangeMs = now;
    buttonPressed = isDown;

    if (buttonPressed) {
      buttonDownAtMs = now;
      longPressHandled = false;
    } else if (!longPressHandled) {
      setSwitchState(!isOn, "button");
    }
  }

  if (buttonPressed && !longPressHandled && (now - buttonDownAtMs) >= kLongPressMs) {
    longPressHandled = true;
    Serial.println(F("[CYD-SWITCH] BOOT long-press (3s) -> launching Wi-Fi Captive Portal"));
    setRgbLed(255, 0, 255);
    device.startSetupPortal();
    drawStatusDot();
  }
}

}  // namespace

void setup() {
  Serial.begin(115200);
  delay(200);
  Serial.println(F("\n[CYD-SWITCH] Booting ESP32-2432S028R Light Switch v" FIRMWARE_VERSION "..."));

  pinMode(kPinLedRed, OUTPUT);
  pinMode(kPinLedGreen, OUTPUT);
  pinMode(kPinLedBlue, OUTPUT);
  pinMode(kPinTftBacklight, OUTPUT);
  pinMode(kPinBootButton, INPUT_PULLUP);
  digitalWrite(kPinTftBacklight, HIGH);

  tft.init();
  tft.setRotation(1);

  touchSpi.begin(kPinTouchClk, kPinTouchMiso, kPinTouchMosi, kPinTouchCs);
  ts.begin(touchSpi);
  ts.setRotation(1);

  applyLedForSwitch();
  drawSwitchScreen();

  // Live cloud variables.
  device.variable("state", &stateStr);
  device.variable("is_on", &isOn);
  device.variable("rssi", []() -> DeviceOSValue {
    return DeviceOSValue(static_cast<int>(device.wifi().rssi()));
  });
  device.variable("uptime_s", []() -> DeviceOSValue {
    return DeviceOSValue(static_cast<uint32_t>(millis() / 1000));
  });

  // Remote functions callable from DeviceOS dashboard / CLI / API.
  device.function("toggle", [](const String& arg) -> int {
    (void)arg;
    setSwitchState(!isOn, "remote");
    return isOn ? 1 : 0;
  });

  device.function("set", [](const String& arg) -> int {
    const int parsed = parseSwitchCommand(arg);
    if (parsed < 0) {
      return -1;
    }
    const bool nextOn = (parsed == 2) ? !isOn : (parsed == 1);
    setSwitchState(nextOn, "remote");
    return isOn ? 1 : 0;
  });

  device.function("reboot", [](const String& arg) -> int {
    (void)arg;
    Serial.println(F("[CYD-SWITCH] fn reboot() scheduled in 500ms"));
    pendingRebootAtMs = millis() + 500;
    return 1;
  });

  // Event Bus subscription so other devices, CLI, or UI can control the switch.
  device.subscribe("switch/set", [](const DeviceOSEvent& ev) {
    Serial.printf("[CYD-SWITCH] Event %s: %s\n", ev.name.c_str(), ev.data.c_str());
    const int parsed = parseSwitchCommand(String(ev.data.c_str()));
    if (parsed >= 0) {
      const bool nextOn = (parsed == 2) ? !isOn : (parsed == 1);
      setSwitchState(nextOn, "event");
    }
  });

  device.onConnected([]() {
    Serial.println(F("[CYD-SWITCH] Connected to DeviceOS Cloud!"));
    drawStatusDot();
    String payload = "{\"state\":\"" + stateStr + "\",\"source\":\"boot\"}";
    device.publish("switch/state", payload);
  });

  device.onDisconnected([]() {
    Serial.println(F("[CYD-SWITCH] Disconnected from DeviceOS Cloud."));
    drawStatusDot();
  });

  device.onOtaProgress([](const DeviceOSOtaProgress& p) {
    Serial.printf(
        "[CYD-SWITCH] OTA #%lld (v%s): %s %d%% %s\n",
        static_cast<long long>(p.deploymentId),
        p.version.c_str(),
        p.status.c_str(),
        p.progress,
        p.error.c_str());
    drawOtaProgressScreen(p);
  });

  DeviceOSOptions opts;
  opts.firmwareVersion = FIRMWARE_VERSION;
  opts.defaultDeviceName = "esp32-cyd-switch";
  opts.autoStartPortalIfUnconfigured = true;
  opts.enableSerialCli = true;
  opts.enableOta = true;
  opts.variableSyncIntervalMs = 5000;
  device.begin(opts);

  drawStatusDot();
}

void loop() {
  device.loop();
  updateTouchscreen();
  updateBootButton();

  if (pendingRebootAtMs != 0 && static_cast<int32_t>(millis() - pendingRebootAtMs) >= 0) {
    device.wifi().reboot();
  }
}
