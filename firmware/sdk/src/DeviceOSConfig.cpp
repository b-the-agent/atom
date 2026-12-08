#include "DeviceOSConfig.h"

#if defined(ESP32)
#include <Preferences.h>
#elif defined(ESP8266)
#include <ArduinoJson.h>
#include <LittleFS.h>
#endif

namespace deviceos {

#if defined(ESP32) || defined(ESP8266)
namespace {
constexpr const char* kKeyWifiSsid = "wifi_ssid";
constexpr const char* kKeyWifiPass = "wifi_pass";
constexpr const char* kKeyServerUrl = "server_url";
constexpr const char* kKeyDeviceToken = "device_token";
constexpr const char* kKeyFleet = "fleet";
constexpr const char* kKeyDeviceName = "device_name";
}  // namespace

#endif

#if defined(ESP32)
DeviceOSConfig::DeviceOSConfig(const char* nvsNamespace)
    : nvsNamespace_(nvsNamespace ? nvsNamespace : "deviceos") {}
#elif defined(ESP8266)
DeviceOSConfig::DeviceOSConfig(const char* nvsNamespace)
    : path_(String("/") + (nvsNamespace ? nvsNamespace : "deviceos") + ".json") {}
#else
DeviceOSConfig::DeviceOSConfig(const char* nvsNamespace) {
  (void)nvsNamespace;
}
#endif

bool DeviceOSConfig::load(DeviceOSConfigData& out) const {
#ifdef ESP32
  Preferences prefs;
  if (!prefs.begin(nvsNamespace_, true)) {
    return false;
  }

  out.wifiSsid = prefs.getString(kKeyWifiSsid, "");
  out.wifiPass = prefs.getString(kKeyWifiPass, "");
  out.serverUrl = prefs.getString(kKeyServerUrl, "");
  out.deviceToken = prefs.getString(kKeyDeviceToken, "");
  out.fleet = prefs.getString(kKeyFleet, "");
  out.deviceName = prefs.getString(kKeyDeviceName, "");
  prefs.end();
  return true;
#elif defined(ESP8266)
  if (!LittleFS.begin()) {
    return false;
  }
  File file = LittleFS.open(path_, "r");
  if (!file) {
    return false;
  }
  JsonDocument doc;
  const DeserializationError err = deserializeJson(doc, file);
  file.close();
  if (err) {
    return false;
  }
  out.wifiSsid = doc[kKeyWifiSsid] | "";
  out.wifiPass = doc[kKeyWifiPass] | "";
  out.serverUrl = doc[kKeyServerUrl] | "";
  out.deviceToken = doc[kKeyDeviceToken] | "";
  out.fleet = doc[kKeyFleet] | "";
  out.deviceName = doc[kKeyDeviceName] | "";
  return true;
#else
  if (!hasMemoryStore_) {
    return false;
  }
  out = memoryStore_;
  return true;
#endif
}

bool DeviceOSConfig::save(const DeviceOSConfigData& data) {
#ifdef ESP32
  Preferences prefs;
  if (!prefs.begin(nvsNamespace_, false)) {
    return false;
  }

  prefs.putString(kKeyWifiSsid, data.wifiSsid);
  prefs.putString(kKeyWifiPass, data.wifiPass);
  prefs.putString(kKeyServerUrl, data.serverUrl);
  prefs.putString(kKeyDeviceToken, data.deviceToken);
  prefs.putString(kKeyFleet, data.fleet);
  prefs.putString(kKeyDeviceName, data.deviceName);
  prefs.end();
  return true;
#elif defined(ESP8266)
  if (!LittleFS.begin()) {
    return false;
  }
  File file = LittleFS.open(path_, "w");
  if (!file) {
    return false;
  }
  JsonDocument doc;
  doc[kKeyWifiSsid] = data.wifiSsid;
  doc[kKeyWifiPass] = data.wifiPass;
  doc[kKeyServerUrl] = data.serverUrl;
  doc[kKeyDeviceToken] = data.deviceToken;
  doc[kKeyFleet] = data.fleet;
  doc[kKeyDeviceName] = data.deviceName;
  const size_t written = serializeJson(doc, file);
  file.close();
  return written > 0;
#else
  memoryStore_ = data;
  hasMemoryStore_ = true;
  return true;
#endif
}

bool DeviceOSConfig::clear() {
#ifdef ESP32
  Preferences prefs;
  if (!prefs.begin(nvsNamespace_, false)) {
    return false;
  }
  const bool ok = prefs.clear();
  prefs.end();
  return ok;
#elif defined(ESP8266)
  if (!LittleFS.begin()) {
    return false;
  }
  if (LittleFS.exists(path_)) {
    return LittleFS.remove(path_);
  }
  return true;
#else
  memoryStore_ = DeviceOSConfigData{};
  hasMemoryStore_ = false;
  return true;
#endif
}

bool DeviceOSConfig::setWiFi(const String& ssid, const String& pass) {
  DeviceOSConfigData data;
  load(data);
  data.wifiSsid = ssid;
  data.wifiPass = pass;
  return save(data);
}

bool DeviceOSConfig::setCloud(const String& serverUrl, const String& deviceToken) {
  DeviceOSConfigData data;
  load(data);
  data.serverUrl = serverUrl;
  data.deviceToken = deviceToken;
  return save(data);
}

bool DeviceOSConfig::setFleet(const String& fleet) {
  DeviceOSConfigData data;
  load(data);
  data.fleet = fleet;
  return save(data);
}

bool DeviceOSConfig::setDeviceName(const String& name) {
  DeviceOSConfigData data;
  load(data);
  data.deviceName = name;
  return save(data);
}

bool DeviceOSConfig::hasWiFiCredentials(const DeviceOSConfigData& data) {
  return data.wifiSsid.length() > 0;
}

bool DeviceOSConfig::hasCloudCredentials(const DeviceOSConfigData& data) {
  return data.serverUrl.length() > 0 && data.deviceToken.length() > 0;
}

}  // namespace deviceos
