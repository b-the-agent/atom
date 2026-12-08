#ifndef DEVICE_OS_CONFIG_H
#define DEVICE_OS_CONFIG_H

#include <Arduino.h>

namespace deviceos {

struct DeviceOSConfigData {
  String wifiSsid;
  String wifiPass;
  String serverUrl;
  String deviceToken;
  String fleet;
  String deviceName;
};

class DeviceOSConfig {
 public:
  explicit DeviceOSConfig(const char* nvsNamespace = "deviceos");

  bool load(DeviceOSConfigData& out) const;
  bool save(const DeviceOSConfigData& data);
  bool clear();

  bool setWiFi(const String& ssid, const String& pass);
  bool setCloud(const String& serverUrl, const String& deviceToken);
  bool setFleet(const String& fleet);
  bool setDeviceName(const String& name);

  static bool hasWiFiCredentials(const DeviceOSConfigData& data);
  static bool hasCloudCredentials(const DeviceOSConfigData& data);

 private:
#if defined(ESP32)
  const char* nvsNamespace_;
#elif defined(ESP8266)
  String path_;
#else
  DeviceOSConfigData memoryStore_;
  bool hasMemoryStore_ = false;
#endif
};

}  // namespace deviceos

#endif  // DEVICE_OS_CONFIG_H
