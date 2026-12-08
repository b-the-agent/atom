#ifndef DEVICE_OS_CLIENT_H
#define DEVICE_OS_CLIENT_H

#include <Arduino.h>
#include <WebSocketsClient.h>

#include <functional>
#include <map>
#include <string>
#include <vector>

#include "DeviceOSConfig.h"
#include "DeviceOSOTA.h"
#include "DeviceOSProtocol.h"
#include "DeviceOSWiFi.h"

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
};

using FunctionHandler = std::function<int(const String&)>;
using EventCallback = std::function<void(const DeviceEvent&)>;
using VariableGetter = std::function<DeviceValue()>;

class DeviceOSClient {
 public:
  DeviceOSClient();

  void begin(const DeviceOSOptions& options = DeviceOSOptions());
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

  void startWebSocketIfReady();
  void stopWebSocket();
  void handleWebSocketEvent(WStype_t type, uint8_t* payload, size_t length);
  void handleIncomingText(const std::string& text);
  void runPendingOta(const OtaUpdate& ota);
  void sendHelloAndResubscribe();
  void syncVariables(bool forceAll);
  bool sendRawFrame(const std::string& json);

  DeviceOSOptions options_;
  DeviceOSWiFi* wifi_ = nullptr;
  WebSocketsClient ws_;

  bool wsStarted_ = false;
  bool wsConnected_ = false;
  uint32_t lastVarSyncMs_ = 0;
  uint32_t lastPingMs_ = 0;

  bool hasPendingOta_ = false;
  OtaUpdate pendingOta_;
  bool otaInProgress_ = false;
  uint32_t otaRebootAtMs_ = 0;

  std::map<std::string, VariableBinding> variables_;
  std::map<std::string, DeviceValue> directVariables_;
  std::map<std::string, FunctionHandler> functions_;
  std::vector<Subscription> subscriptions_;

  std::function<void()> onConnectedCb_;
  std::function<void()> onDisconnectedCb_;
  OtaProgressCallback onOtaProgressCb_;
};

}  // namespace deviceos

#endif  // DEVICE_OS_CLIENT_H
