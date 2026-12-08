#ifndef DEVICE_OS_WIFI_H
#define DEVICE_OS_WIFI_H

#include <Arduino.h>

#include <functional>

#include "DeviceOSConfig.h"

#if defined(ESP32)
#include <DNSServer.h>
#include <WebServer.h>
#include <WiFi.h>
#elif defined(ESP8266)
#include <ESP8266WiFi.h>
#endif

#if defined(ESP32) || defined(ESP8266)
#define DEVICEOS_HAS_WIFI 1
#endif

namespace deviceos {

struct DeviceOSCliHooks {
  std::function<bool(const String& name, const String& data)> onPublish;
  std::function<bool()> isCloudConnected;
  std::function<void()> onCloudConfigChanged;
};

class DeviceOSWiFi {
 public:
  explicit DeviceOSWiFi(const char* nvsNamespace = "deviceos");

  void begin(
      const DeviceOSConfigData& defaults,
      bool autoStartPortalIfUnconfigured = true,
      bool enableSerialCli = true,
      Stream* cliStream = &Serial);

  void loop();

  void setCliHooks(const DeviceOSCliHooks& hooks);

  bool setWiFi(const String& ssid, const String& pass);
  bool setCloud(const String& url, const String& token);
  bool clearCredentials();

  void startSetupPortal();
  void stopSetupPortal();
  bool isPortalActive() const { return portalActive_; }

  bool isWiFiConnected() const;
  String localIP() const;
  int32_t rssi() const;
  String portalSSID() const { return portalSsid_; }
  // WiFi.begin() calls since boot.
  uint32_t connectAttempts() const { return connectAttempts_; }

  const DeviceOSConfigData& config() const { return configData_; }

  void processCliLine(const String& line);
  void printStatus();
  void reboot();

 private:
  void loadOrApplyDefaults(const DeviceOSConfigData& defaults);
  void attemptWiFiConnect();
  void handleSerialCli();
  void printHelp();
  void handleWifiScanCommand();
  String buildPortalSsid() const;
  String renderPortalHtml() const;
  static String htmlEscape(const String& raw);

  DeviceOSConfig configStore_;
  DeviceOSConfigData configData_;
  DeviceOSCliHooks cliHooks_;

  bool portalActive_ = false;
  bool cliEnabled_ = true;
  Stream* cliStream_ = &Serial;
  String cliBuffer_;
  String portalSsid_;

  bool wasConnected_ = false;
  bool connectInFlight_ = false;
  uint32_t reconnectDelayMs_ = 2000;
  uint32_t pendingRebootAtMs_ = 0;
  uint32_t connectAttempts_ = 0;

#ifdef DEVICEOS_HAS_WIFI
  uint32_t lastConnectAttemptMs_ = 0;
#endif
#ifdef ESP32
  DNSServer dnsServer_;
  WebServer* webServer_ = nullptr;
#endif
};

}  // namespace deviceos

#endif  // DEVICE_OS_WIFI_H
