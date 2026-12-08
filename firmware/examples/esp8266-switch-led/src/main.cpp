#include <Arduino.h>
#include <ArduinoJson.h>
#include <DeviceOS.h>

#ifndef FIRMWARE_VERSION
#define FIRMWARE_VERSION "0.2.0"
#endif

#ifndef DEVICEOS_SERVER_URL
#define DEVICEOS_SERVER_URL "https://atom.raygen.dev"
#endif

namespace {

// The ESP-12 built-in LED on GPIO2 is wired active-LOW. It is the status LED, and while
// connected the light's state takes it over.
StatusMonoLed statusLed(LED_BUILTIN, true);
LEDStatus light(RGB_COLOR_WHITE, LED_PATTERN_SOLID, LED_PRIORITY_IMPORTANT);

DeviceOS device;
String stateStr = "off";

// Every TLS write on the ESP8266 blocks until the server ACKs it (~1 RTT), so the
// event path only touches the LED; `state` reaches the cloud via the change-only sync.
void setLight(bool on) {
  if (on) {
    light.on();
  } else {
    light.off();
  }
  stateStr = on ? "on" : "off";
}

// switch/state payloads look like {"state":"on","source":"touch"}.
void handleSwitchState(const DeviceOSEvent& ev) {
  JsonDocument doc;
  if (deserializeJson(doc, ev.data.c_str()) != DeserializationError::Ok) {
    return;
  }
  const char* state = doc["state"] | "";
  if (strcmp(state, "on") == 0) {
    setLight(true);
  } else if (strcmp(state, "off") == 0) {
    setLight(false);
  }
}

}  // namespace

void setup() {
  Serial.begin(115200);
  delay(200);
  Serial.println(F("\n[SWITCH-LED] Booting ESP8266 switch mirror v" FIRMWARE_VERSION "..."));

  setLight(false);

  device.variable("state", &stateStr);
  device.subscribe("switch/state", handleSwitchState);

  // Offline, the LED shows the connection status instead of the light.
  device.onConnected([]() {
    Serial.println(F("[SWITCH-LED] Connected to Atom."));
    light.setActive(true);
  });
  device.onDisconnected([]() {
    Serial.println(F("[SWITCH-LED] Disconnected from Atom."));
    light.setActive(false);
  });

  DeviceOSOptions opts;
  opts.firmwareVersion = FIRMWARE_VERSION;
  opts.defaultServerUrl = DEVICEOS_SERVER_URL;
  opts.defaultDeviceName = "esp8266-switch-led";
  opts.autoStartPortalIfUnconfigured = false;
  opts.enableSerialCli = true;
  opts.enableOta = false;
  opts.variableSyncIntervalMs = 1000;
  device.begin(statusLed, opts);
}

void loop() {
  device.loop();
}
