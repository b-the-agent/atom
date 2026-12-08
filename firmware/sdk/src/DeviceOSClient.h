#ifndef DEVICE_OS_CLIENT_H
#define DEVICE_OS_CLIENT_H

#include <Arduino.h>
#include <WebSocketsClient.h>

#include <functional>
#include <map>
#include <string>
#include <vector>

#include "DeviceOSConfig.h"
#include "DeviceOSLed.h"
#include "DeviceOSOTA.h"
#include "DeviceOSProtocol.h"
#include "DeviceOSScope.h"
#include "DeviceOSTelemetry.h"
#include "DeviceOSWiFi.h"

// Telemetry defaults: modest on ESP8266, whose heap is shared with the TLS stack.
#ifdef ESP8266
#define DEVICEOS_TELEMETRY_DEFAULT(esp8266, other) esp8266
#else
#define DEVICEOS_TELEMETRY_DEFAULT(esp8266, other) other
#endif
#ifndef DEVICEOS_TELEMETRY_SPANS
#define DEVICEOS_TELEMETRY_SPANS DEVICEOS_TELEMETRY_DEFAULT(12, 32)
#endif
#ifndef DEVICEOS_TELEMETRY_LOGS
#define DEVICEOS_TELEMETRY_LOGS DEVICEOS_TELEMETRY_DEFAULT(12, 32)
#endif
#ifndef DEVICEOS_TELEMETRY_RECORDS
#define DEVICEOS_TELEMETRY_RECORDS DEVICEOS_TELEMETRY_DEFAULT(16, 48)
#endif
#ifndef DEVICEOS_TELEMETRY_FRAME_BYTES
#define DEVICEOS_TELEMETRY_FRAME_BYTES DEVICEOS_TELEMETRY_DEFAULT(3072, 6000)
#endif

namespace deviceos {

struct DeviceOSOptions {
  String firmwareVersion = "1.0.0";
  String defaultWifiSsid;
  String defaultWifiPass;
  String defaultServerUrl;
  String defaultDeviceToken;
  String defaultFleet;
  String defaultDeviceName;
  bool autoStartPortalIfUnconfigured = true;
  bool enableSerialCli = true;
  bool enableOta = true;
  uint32_t variableSyncIntervalMs = 5000;
  uint32_t heartbeatIntervalMs = 25000;
  const char* nvsNamespace = "deviceos";
  Stream* cliStream = &Serial;

  // Spans, logs and sensor records, buffered in RAM and flushed over the WebSocket.
  bool enableTelemetry = true;
  uint32_t telemetryFlushMs = 5000;
  uint32_t telemetrySampleMs = 10000;  // "sys" channel and watch() sampling; 0 disables
  uint16_t telemetrySpanCapacity = DEVICEOS_TELEMETRY_SPANS;
  uint16_t telemetryLogCapacity = DEVICEOS_TELEMETRY_LOGS;
  uint16_t telemetryRecordCapacity = DEVICEOS_TELEMETRY_RECORDS;
  uint16_t telemetryMaxFrameBytes = DEVICEOS_TELEMETRY_FRAME_BYTES;
  uint32_t scopeTickMs = 100;  // scope() sampling period
};

using FunctionHandler = std::function<int(const String&)>;
using EventCallback = std::function<void(const DeviceEvent&)>;
using VariableGetter = std::function<DeviceValue()>;
using WatchFn = std::function<float()>;

class DeviceOSClient {
 public:
  DeviceOSClient();

  // Every device has a status LED: pass the display it lives on, such as
  // StatusNeoPixel(pin, index) or StatusMonoLed(pin). It must outlive the client.
  void begin(StatusDisplay& statusDisplay, const DeviceOSOptions& options = DeviceOSOptions());
  template <typename Missing = void>
  void begin(const DeviceOSOptions& = DeviceOSOptions()) {
    static_assert(
        sizeof(Missing*) == 0,
        "Atom needs a status LED: device.begin(statusDisplay, options), where statusDisplay "
        "is a StatusNeoPixel, StatusMonoLed or your own StatusDisplay");
  }
  void loop();

  // Particle-style cloud variable registration.
  bool variable(const String& key, int* ptr);
  bool variable(const String& key, float* ptr);
  bool variable(const String& key, double* ptr);
  bool variable(const String& key, bool* ptr);
  bool variable(const String& key, String* ptr);
  bool variable(const String& key, VariableGetter getter);

  // Direct variable update (auto-pushes variable.set when connected).
  bool setVariable(const String& key, const DeviceValue& value);
  bool setVariable(const String& key, int value) { return setVariable(key, DeviceValue(value)); }
  bool setVariable(const String& key, float value) { return setVariable(key, DeviceValue(value)); }
  bool setVariable(const String& key, double value) { return setVariable(key, DeviceValue(value)); }
  bool setVariable(const String& key, bool value) { return setVariable(key, DeviceValue(value)); }
  bool setVariable(const String& key, const char* value) { return setVariable(key, DeviceValue(value)); }
  bool setVariable(const String& key, const String& value) {
    return setVariable(key, DeviceValue(std::string(value.c_str())));
  }

  // Particle-style remote function registration.
  bool function(const String& name, FunctionHandler handler);

  // Global Event Bus publish / subscribe.
  bool publish(
      const String& name,
      const String& data = "",
      const String& fleet = "",
      bool isPrivate = false);
  bool subscribe(const String& prefix, EventCallback callback, const String& fleet = "");
  bool unsubscribe(const String& prefix);

  // Connection & OTA lifecycle callbacks & state.
  void onConnected(std::function<void()> cb) { onConnectedCb_ = std::move(cb); }
  void onDisconnected(std::function<void()> cb) { onDisconnectedCb_ = std::move(cb); }
  void onOtaProgress(OtaProgressCallback cb) { onOtaProgressCb_ = std::move(cb); }
  bool isConnected() const { return wsConnected_; }
  bool isWiFiConnected() const { return wifi_ ? wifi_->isWiFiConnected() : false; }

  // Wi-Fi & portal convenience wrappers.
  DeviceOSWiFi& wifi() { return *wifi_; }
  bool setWiFi(const String& ssid, const String& pass);
  bool setCloud(const String& url, const String& token);
  bool clearCredentials();
  void startSetupPortal();
  void stopSetupPortal();
  bool isPortalActive() const { return wifi_ ? wifi_->isPortalActive() : false; }

  // Telemetry: sensor records (AlloyLogger-style), RAII spans and leveled logs.
  //   device.log("bno055").set("heading", h).set("pitch", p);  // commits at ';'
  //   device.log("battery", volts);                            // field "value"
  TelemetryRecord log(const char* channel) { return telemetry_.record(channel); }
  void log(const char* channel, float value) { telemetry_.record(channel).set("value", value); }
  // Ends at scope exit or span.end(); spans opened inside it become its children.
  TelemetrySpan span(const String& name) { return telemetry_.startSpan(name.c_str()); }
  void debug(const String& text) { telemetry_.log(LogLevel::Debug, text.c_str()); }
  void info(const String& text) { telemetry_.log(LogLevel::Info, text.c_str()); }
  void warn(const String& text) { telemetry_.log(LogLevel::Warn, text.c_str()); }
  void error(const String& text) { telemetry_.log(LogLevel::Error, text.c_str()); }
  // Sampled into `channel` every telemetrySampleMs alongside "sys".
  bool watch(const char* channel, const char* field, WatchFn fn);
  // AlloyLogger's software oscilloscope: streams every GPIO the sketch configured on the "io"
  // channel (gpioN level, gpioN_hz toggle rate). ESP32, ESP32-S3 and ESP32-C3 only.
  DeviceOSClient& scope();
  Telemetry& telemetry() { return telemetry_; }

 private:
  struct VariableBinding {
    VariableGetter getter;
    DeviceValue lastSent;
    bool hasLastSent = false;
  };

  struct Subscription {
    std::string prefix;
    std::string fleet;
    EventCallback callback;
  };

  struct Watch {
    std::string channel;
    std::string field;
    WatchFn fn;
  };

  void startWebSocketIfReady();
  void stopWebSocket();
  void handleWebSocketEvent(WStype_t type, uint8_t* payload, size_t length);
  void handleIncomingText(const std::string& text);
  void runPendingOta(const OtaUpdate& ota);
  void sendHelloAndResubscribe();
  // Chip and network facts; withVitals adds the current "sys" readings.
  std::map<std::string, DeviceValue> collectInfo(bool withVitals);
  void syncVariables(bool forceAll);
  bool sendRawFrame(const std::string& json);
  void beginTelemetry();
  void trackWiFiTelemetry();
  void startCloudConnectSpan();
  TelemetrySpan startOtaSpan(const OtaUpdate& ota);
  void sampleTelemetry();
  void startScope();
  void flushTelemetry(uint32_t now);
  void showStatus();

  DeviceOSOptions options_;
  DeviceOSWiFi* wifi_ = nullptr;
  WebSocketsClient ws_;

  bool wsStarted_ = false;
  bool wsConnected_ = false;
  uint32_t lastVarSyncMs_ = 0;
  uint32_t lastPingMs_ = 0;

  bool hasPendingOta_ = false;
  OtaUpdate pendingOta_;
  std::string pendingOtaStatus_;  // an ota.status that failed to send, resent on reconnect
  bool otaInProgress_ = false;
  uint32_t otaRebootAtMs_ = 0;

  std::map<std::string, VariableBinding> variables_;
  std::map<std::string, DeviceValue> directVariables_;
  std::map<std::string, FunctionHandler> functions_;
  std::vector<Subscription> subscriptions_;

  Telemetry telemetry_;
  std::vector<Watch> watches_;
  TelemetrySpan wifiSpan_;
  TelemetrySpan cloudSpan_;
  bool wifiWasUp_ = false;
  std::string serverHost_;
  uint16_t serverPort_ = 0;
  bool serverTls_ = false;
  uint32_t lastSampleMs_ = 0;
  uint32_t lastFlushMs_ = 0;
  bool flushing_ = false;
  DeviceOSScope scope_;
  bool scopeEnabled_ = false;
  uint32_t lastScopeMs_ = 0;
  uint32_t lastLoopMs_ = 0;
  uint32_t loopMaxMs_ = 0;
  LEDSignal statusSignal_ = LED_SIGNAL_COUNT;

  std::function<void()> onConnectedCb_;
  std::function<void()> onDisconnectedCb_;
  OtaProgressCallback onOtaProgressCb_;
};

}  // namespace deviceos

#endif  // DEVICE_OS_CLIENT_H
