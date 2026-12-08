#ifndef DEVICE_OS_CLIENT_H
#define DEVICE_OS_CLIENT_H

#include <Arduino.h>
#include <WebSocketsClient.h>

#include <ctime>
#include <functional>
#include <map>
#include <string>
#include <vector>

#include "DeviceOSConfig.h"
#include "DeviceOSLed.h"
#include "DeviceOSOTA.h"
#include "DeviceOSProtocol.h"
#include "DeviceOSScope.h"
#include "DeviceOSSystem.h"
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
  // Ping interval until the server's keepalive_s arrives; Particle.keepAlive() overrides both.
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
// Particle handler forms: (name, data) and (name, data, size, type); binary data is decoded.
using SimpleEventHandler = std::function<void(const char* name, const char* data)>;
using TypedEventHandler =
    std::function<void(const char* name, const char* data, size_t size, ContentType type)>;
using VariableGetter = std::function<DeviceValue()>;
using WatchFn = std::function<float()>;
// Runs once per WITH_ACK publish that publish() accepted: on publish.ack, or after 20 s with
// ok = false, or with ok = false when the connection drops first.
using PublishAckCallback = std::function<void(bool ok, const String& error)>;
using SystemEventHandler = std::function<void(system_event_t event, int param)>;
using PowerVitalsCallback = std::function<void(PowerVitals& power)>;

class DeviceOSClient;

// Handle to a cloud-synced JSON document (Particle.ledger). Cheap to copy.
class Ledger {
 public:
  enum SetMode { REPLACE, MERGE };
  using SyncCallback = std::function<void(Ledger ledger)>;
  using AckCallback = std::function<void(bool ok, const String& error)>;

  Ledger() = default;
  bool isValid() const { return client_ != nullptr; }
  String name() const { return String(name_.c_str()); }
  // Last synced (or locally set) contents as a JSON object; "{}" before the first sync.
  String get() const;
  // Writes this device's instance of a device-to-cloud ledger. Sent now when connected,
  // otherwise on the next connect. Returns false for invalid JSON or data over max_ledger_data.
  bool set(const String& json, SetMode mode = REPLACE, AckCallback onAck = nullptr);
  void onSync(SyncCallback cb);
  // Unix ms of the last ledger.sync, or 0 if it never synced.
  int64_t lastSynced() const;
  String scope() const;
  String updatedAt() const;

 private:
  friend class DeviceOSClient;
  Ledger(DeviceOSClient* client, const std::string& name) : client_(client), name_(name) {}

  DeviceOSClient* client_ = nullptr;
  std::string name_;
};

class DeviceOSClient {
 public:
  DeviceOSClient();
  ~DeviceOSClient();

  // The first client constructed; DeviceOS.h maps `Particle` and `System` to it.
  static DeviceOSClient& instance();

  // Every device has a status LED: pass the display it lives on, such as
  // StatusNeoPixel(pin, index) or StatusMonoLed(pin). It must outlive the client.
  // In safe mode (after enterSafeMode() or the `safe_mode` command) begin() never returns: it
  // runs only the cloud loop (OTA, commands) so the application's setup() and loop() stay off.
  void begin(StatusDisplay& statusDisplay, const DeviceOSOptions& options = DeviceOSOptions());
  template <typename Missing = void>
  void begin(const DeviceOSOptions& = DeviceOSOptions()) {
    static_assert(
        sizeof(Missing*) == 0,
        "Atom needs a status LED: device.begin(statusDisplay, options), where statusDisplay "
        "is a StatusNeoPixel, StatusMonoLed or your own StatusDisplay");
  }
  void loop();
  bool process() {
    loop();
    return connected();
  }

  // ---- Cloud (Particle.*) ----
  void connect();
  void disconnect(const CloudDisconnectOptions& options);
  void disconnect() { disconnect(disconnectOptions_); }
  void setDisconnectOptions(const CloudDisconnectOptions& options) {
    disconnectOptions_ = options;
  }
  bool connected() const { return wsConnected_; }
  bool disconnected() const { return !wsConnected_; }
  // Numeric device ID from the `connected` frame; "" until the first connect.
  String deviceID() const;
  // 5..3600 s. Sent to the server now and after every reconnect; returns false out of range.
  bool keepAlive(unsigned seconds);
  int getKeepAlive() const;
  // Server limits; negative while disconnected.
  int maxEventDataSize() const { return wsConnected_ ? limits_.maxEventData : -1; }
  int maxVariableValueSize() const { return wsConnected_ ? limits_.maxVariableValue : -1; }
  int maxFunctionArgumentSize() const { return wsConnected_ ? limits_.maxFunctionArg : -1; }
  // NOW (-1): send now; 0: send now and stop periodic vitals; n: send now and every n seconds.
  // Returns 0, or SYSTEM_ERROR_INVALID_STATE when disconnected (the period is still kept).
  int publishVitals(int periodSeconds = particle::NOW);
  void onPowerVitals(PowerVitalsCallback cb) { powerVitalsCb_ = std::move(cb); }
  bool syncTime();
  bool syncTimePending() const { return timeSyncPending_; }
  bool syncTimeDone() const { return !timeSyncPending_ || !wsConnected_; }
  // millis() of the last time sync, 0 if never.
  uint32_t timeSyncedLast() const { return timeSyncedLastMs_; }
  uint32_t timeSyncedLast(time_t& tm) const {
    tm = static_cast<time_t>(timeSyncedUnixMs_ / 1000);
    return timeSyncedLastMs_;
  }
  Ledger ledger(const char* name);
  // Called with true when the cloud starts the identify blink and false when it stops.
  void onSignal(std::function<void(bool)> cb) { onSignalCb_ = std::move(cb); }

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

  // Global Event Bus publish / subscribe. Every publish returns false when disconnected, when
  // the name or data breaks the server limits, or when the 4-burst / 1-per-second rate limit
  // is exceeded (counted as rate_limited in vitals). Binary types are sent as base64.
  bool publish(
      const String& name,
      const String& data = "",
      const String& fleet = "",
      bool isPrivate = false);
  bool publish(const String& name, PublishFlags flags, PublishAckCallback onAck = nullptr);
  bool publish(
      const String& name,
      const String& data,
      PublishFlags flags,
      PublishAckCallback onAck = nullptr);
  bool publish(
      const String& name,
      const String& data,
      int ttl,
      PublishFlags flags = PublishFlags(),
      PublishAckCallback onAck = nullptr);
  bool publish(
      const String& name,
      const String& data,
      ContentType type,
      PublishFlags flags = PublishFlags(),
      PublishAckCallback onAck = nullptr);
  bool publish(
      const String& name,
      const uint8_t* data,
      size_t size,
      ContentType type,
      PublishFlags flags = PublishFlags(),
      PublishAckCallback onAck = nullptr);
  bool publish(
      const String& name,
      const char* data,
      size_t size,
      ContentType type,
      PublishFlags flags = PublishFlags(),
      PublishAckCallback onAck = nullptr);
  bool subscribe(const String& prefix, EventCallback callback, const String& fleet = "");
  bool subscribe(const String& prefix, SimpleEventHandler handler, const String& fleet = "");
  bool subscribe(const String& prefix, TypedEventHandler handler, const String& fleet = "");
  bool unsubscribe(const String& prefix);

  // ---- System (System.*) ----
  String version() const { return DEVICEOS_SDK_VERSION; }
  uint32_t versionNumber() const { return DEVICEOS_SDK_VERSION_NUMBER; }
  uint32_t freeMemory() const { return systemFreeMemory(); }
  uint32_t uptime() const { return systemUptimeSeconds(); }
  uint64_t millis64() const { return systemMillis64(); }
  // Sends device.goodbye, then restarts. `data` is readable as resetReasonData() after boot.
  void reset(uint32_t data = 0);
  // Restarts into safe mode: the next begin() runs only the cloud loop (see begin()).
  void enterSafeMode();
  // Clears the saved Wi-Fi and cloud credentials, then restarts.
  void factoryReset();
  bool isSafeMode() const { return safeMode_; }
  int resetReason() const { return bootInfo().reason; }
  uint32_t resetReasonData() const { return bootInfo().data; }
  // While updates are disabled, an ota.update without `force` is answered `deferred` and
  // installed once enableUpdates() is called.
  void enableUpdates();
  void disableUpdates() { updatesEnabled_ = false; }
  bool updatesEnabled() const { return updatesEnabled_; }
  bool updatesPending() const { return hasDeferredOta_; }
  bool updatesForced() const { return updatesForced_; }
  particle::UpdateStatus updateStatus() const;
  // While resets are disabled, the cloud's reset / safe_mode / factory_reset commands and the
  // reboot after an OTA wait until enableReset().
  void enableReset() { resetEnabled_ = true; }
  void disableReset() { resetEnabled_ = false; }
  bool resetEnabled() const { return resetEnabled_; }
  bool resetPending() const { return pendingReset_ != PendingReset::None; }
  // events is a mask such as cloud_status | network_status.
  void on(system_event_t events, SystemEventHandler handler);
  void on(system_event_t events, std::function<void()> handler);
  void off(system_event_t events);
  // STOP / ULTRA_LOW_POWER: ESP32 light sleep, then reconnects. HIBERNATE: deep sleep (resets
  // on wake). Sends device.goodbye with sleep_seconds and closes the cloud first. ESP8266
  // supports HIBERNATE with a duration only (GPIO16 wired to RST).
  SystemSleepResult sleep(const SystemSleepConfiguration& config);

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
  friend class Ledger;

  enum class PendingReset : uint8_t { None, Reset, SafeMode, FactoryReset, OtaReboot };

  struct VariableBinding {
    VariableGetter getter;
    DeviceValue lastSent;
    bool hasLastSent = false;
  };

  struct PendingAck {
    std::string id;
    uint32_t sentMs;
    PublishAckCallback callback;
  };

  struct SystemHandler {
    system_event_t events;
    SystemEventHandler handler;
  };

  struct LedgerState {
    std::string data = "{}";
    std::string scope;
    std::string updatedAt;
    int64_t lastSyncedMs = 0;
    // Local writes not yet sent; a MERGE after a REPLACE stays a REPLACE.
    bool hasPending = false;
    std::string pending;
    Ledger::SetMode pendingMode = Ledger::REPLACE;
    std::string requestId;
    Ledger::AckCallback onAck;
    Ledger::SyncCallback onSync;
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
  void handleConnectedFrame(const IncomingFrame& frame);
  void handleVariableGet(const RequestFrame& request);
  void handleOtaUpdate(const OtaUpdate& ota);
  void handleCommand(const std::string& commandId, const std::string& command);
  void handleTime(const RequestFrame& time);
  void handleLedgerSync(const LedgerSyncFrame& sync);
  void handlePublishAck(const AckFrame& ack);
  void handleLedgerAck(const AckFrame& ack);
  void runPendingOta(const OtaUpdate& ota);
  void sendHelloAndResubscribe();
  // Chip and network facts; withVitals adds the current "sys" readings.
  std::map<std::string, DeviceValue> collectInfo(bool withVitals);
  void syncVariables(bool forceAll);
  bool sendRawFrame(const std::string& json);
  bool publishEvent(PublishFrame& frame, PublishFlags flags, PublishAckCallback onAck);
  void failPendingAcks(const char* error);
  void expirePendingAcks(uint32_t now);
  void sendVitals();
  void setSignal(bool on);
  void fireSystemEvent(system_event_t event, int param);
  void setCloudStatus(int status);
  void trackSystemState();
  void requestReset(PendingReset kind);
  void runPendingReset();
  // Sends device.goodbye (when reason is set) and closes the WebSocket.
  void closeCloud(const char* reason, uint32_t sleepSeconds, uint32_t ackWaitMs);
  [[noreturn]] void restartWith(int reason, uint32_t data, bool safeMode, const char* goodbye);
  uint32_t pingIntervalMs() const;
  bool nameFits(const String& name, int limit) const;
  LedgerState* findLedger(const std::string& name);
  bool ledgerSet(const std::string& name, const String& json, Ledger::SetMode mode,
                 Ledger::AckCallback onAck);
  void flushLedger(const std::string& name, LedgerState& state);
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

  // Cloud session.
  bool autoConnect_ = true;
  bool closing_ = false;
  CloudDisconnectOptions disconnectOptions_;
  bool hasDeviceId_ = false;
  int64_t deviceId_ = 0;
  ServerLimits limits_;
  TokenBucket publishBucket_;
  int serverKeepaliveS_ = 0;
  int userKeepaliveS_ = 0;
  bool awaitingPong_ = false;
  uint32_t pingSentMs_ = 0;
  int32_t roundTripMs_ = -1;
  uint32_t nextId_ = 0;
  std::vector<PendingAck> pendingAcks_;
  bool helloSentSinceBoot_ = false;

  // Time sync.
  bool timeSyncPending_ = false;
  std::string timeRequestId_;
  uint32_t timeSyncSentMs_ = 0;
  uint32_t timeSyncedLastMs_ = 0;
  int64_t timeSyncedUnixMs_ = 0;

  // Vitals.
  int vitalsPeriodS_ = 0;
  uint32_t lastVitalsMs_ = 0;
  uint32_t vitalsLoopMaxMs_ = 0;
  uint32_t wifiDisconnects_ = 0;
  uint32_t cloudAttempts_ = 0;
  uint32_t cloudDisconnects_ = 0;
  uint32_t publishesSent_ = 0;
  uint32_t publishesRateLimited_ = 0;
  PowerVitalsCallback powerVitalsCb_;

  // System state.
  bool safeMode_ = false;
  bool updatesEnabled_ = true;
  bool updatesForced_ = false;
  bool hasDeferredOta_ = false;
  OtaUpdate deferredOta_;
  bool otaBeginFired_ = false;
  bool resetEnabled_ = true;
  PendingReset pendingReset_ = PendingReset::None;
  // The cloud command behind pendingReset_, answered "done" just before the restart.
  std::string pendingResetCommandId_;
  std::string pendingResetCommand_;
  bool setupRequested_ = false;
  std::vector<SystemHandler> systemHandlers_;
  int cloudStatus_ = -1;
  int networkStatus_ = -1;
  uint32_t seenWifiAttempts_ = 0;
  bool portalWasActive_ = false;

  // Identify blink.
  bool signaling_ = false;
  std::function<void(bool)> onSignalCb_;

  std::map<std::string, LedgerState> ledgers_;

  std::function<void()> onConnectedCb_;
  std::function<void()> onDisconnectedCb_;
  OtaProgressCallback onOtaProgressCb_;

  static DeviceOSClient* instance_;
};

}  // namespace deviceos

#endif  // DEVICE_OS_CLIENT_H
