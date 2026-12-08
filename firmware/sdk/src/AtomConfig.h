#ifndef ATOM_CONFIG_H
#define ATOM_CONFIG_H

#include <Arduino.h>

#include <string>

namespace atom {

struct AtomConfigData {
  String wifiSsid;
  String wifiPass;
  String serverUrl;
  String deviceToken;
  String fleet;
  String deviceName;
};

class AtomConfig {
 public:
  explicit AtomConfig(const char* nvsNamespace = "atom");

  bool load(AtomConfigData& out) const;
  bool save(const AtomConfigData& data);
  bool clear();

  bool setWiFi(const String& ssid, const String& pass);
  bool setCloud(const String& serverUrl, const String& deviceToken);
  bool setFleet(const String& fleet);
  bool setDeviceName(const String& name);

  static bool hasWiFiCredentials(const AtomConfigData& data);
  static bool hasCloudCredentials(const AtomConfigData& data);

  // Saved values of persistent() states, as JSON, kept apart from the credentials so clearing
  // either leaves the other.
  static bool loadState(const std::string& key, std::string& json);
  static bool saveState(const std::string& key, const std::string& json);

 private:
#if defined(ESP32)
  const char* nvsNamespace_;
#elif defined(ESP8266)
  String path_;
#elif defined(__ZEPHYR__)
  std::string ns_;
#else
  AtomConfigData memoryStore_;
  bool hasMemoryStore_ = false;
#endif
};

}  // namespace atom

#endif  // ATOM_CONFIG_H
