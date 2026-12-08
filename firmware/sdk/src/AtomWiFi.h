#ifndef ATOM_WIFI_H
#define ATOM_WIFI_H

#include <Arduino.h>

#include <functional>

#include "AtomConfig.h"

#if defined(ESP32)
#include <DNSServer.h>
#include <WebServer.h>
#include <WiFi.h>
#elif defined(ESP8266)
#include <ESP8266WiFi.h>
#elif defined(__ZEPHYR__)
#include <WiFi.h>
#endif

#if defined(ESP32) || defined(ESP8266) || defined(__ZEPHYR__)
#define ATOM_HAS_WIFI 1
#endif

namespace atom {

struct AtomCliHooks {
  std::function<bool(const String& name, const String& data)> onPublish;
  std::function<bool()> isCloudConnected;
  std::function<void()> onCloudConfigChanged;
};

class AtomWiFi {
 public:
  explicit AtomWiFi(const char* nvsNamespace = "atom");

  void begin(
      const AtomConfigData& defaults,
      bool autoStartPortalIfUnconfigured = true,
      bool enableSerialCli = true,
      Stream* cliStream = &Serial);

  void loop();

  void setCliHooks(const AtomCliHooks& hooks);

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

  const AtomConfigData& config() const { return configData_; }

  void processCliLine(const String& line);
  void printStatus();
  void reboot();

 private:
  void loadOrApplyDefaults(const AtomConfigData& defaults);
  void attemptWiFiConnect();
  void handleSerialCli();
  void printHelp();
  void handleWifiScanCommand();
  String buildPortalSsid() const;
  String renderPortalHtml() const;
  static String htmlEscape(const String& raw);

  AtomConfig configStore_;
  AtomConfigData configData_;
  AtomCliHooks cliHooks_;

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

#ifdef ATOM_HAS_WIFI
  uint32_t lastConnectAttemptMs_ = 0;
#endif
#ifdef ESP32
  DNSServer dnsServer_;
  WebServer* webServer_ = nullptr;
#endif
};

}  // namespace atom

#endif  // ATOM_WIFI_H
