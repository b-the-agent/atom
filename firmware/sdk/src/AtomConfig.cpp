#include "AtomConfig.h"

#include <map>

#if defined(ESP32)
#include <Preferences.h>
#elif defined(ESP8266)
#include <LittleFS.h>

#include "AtomJson.h"
#endif

namespace atom {

#if defined(ESP32) || defined(ESP8266)
namespace {
constexpr const char* kKeyWifiSsid = "wifi_ssid";
constexpr const char* kKeyWifiPass = "wifi_pass";
constexpr const char* kKeyServerUrl = "server_url";
constexpr const char* kKeyDeviceToken = "device_token";
constexpr const char* kKeyFleet = "fleet";
constexpr const char* kKeyDeviceName = "device_name";
constexpr const char* kKeys[] = {
    kKeyWifiSsid, kKeyWifiPass, kKeyServerUrl, kKeyDeviceToken, kKeyFleet, kKeyDeviceName};

// Boards flashed before the rename keep their Wi-Fi and cloud credentials under "deviceos";
// move them to "atom" once so an OTA to this firmware does not knock the board offline.
constexpr const char* kLegacyNamespace = "deviceos";

void migrateLegacyStore(const char* nvsNamespace) {
  if (strcmp(nvsNamespace, "atom") != 0) {
    return;
  }
#if defined(ESP32)
  Preferences legacy;
  // Read-only so a board with no legacy store does not create an empty one.
  if (!legacy.begin(kLegacyNamespace, true)) {
    return;
  }
  Preferences current;
  if (!current.begin(nvsNamespace, false)) {
    legacy.end();
    return;
  }
  for (const char* key : kKeys) {
    if (legacy.isKey(key) && !current.isKey(key)) {
      current.putString(key, legacy.getString(key, ""));
    }
  }
  current.end();
  legacy.end();
  if (legacy.begin(kLegacyNamespace, false)) {
    legacy.clear();
    legacy.end();
  }
#elif defined(ESP8266)
  const String legacyPath = String("/") + kLegacyNamespace + ".json";
  const String path = String("/") + nvsNamespace + ".json";
  if (LittleFS.begin() && LittleFS.exists(legacyPath) && !LittleFS.exists(path)) {
    LittleFS.rename(legacyPath, path);
  }
#endif
}
}  // namespace

#endif

#if defined(ESP32)
AtomConfig::AtomConfig(const char* nvsNamespace)
    : nvsNamespace_(nvsNamespace ? nvsNamespace : "atom") {
  migrateLegacyStore(nvsNamespace_);
}
#elif defined(ESP8266)
AtomConfig::AtomConfig(const char* nvsNamespace)
    : path_(String("/") + (nvsNamespace ? nvsNamespace : "atom") + ".json") {
  migrateLegacyStore(nvsNamespace ? nvsNamespace : "atom");
}
#else
AtomConfig::AtomConfig(const char* nvsNamespace) {
  (void)nvsNamespace;
}
#endif

bool AtomConfig::load(AtomConfigData& out) const {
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
  // Read as text for the SDK's one JSON parser; a File reader would be another copy of it.
  const String text = file.readString();
  file.close();
  JsonDocument doc;
  const DeserializationError err = parseJson(doc, text.c_str());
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

bool AtomConfig::save(const AtomConfigData& data) {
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
  doc[kKeyWifiSsid] = data.wifiSsid.c_str();
  doc[kKeyWifiPass] = data.wifiPass.c_str();
  doc[kKeyServerUrl] = data.serverUrl.c_str();
  doc[kKeyDeviceToken] = data.deviceToken.c_str();
  doc[kKeyFleet] = data.fleet.c_str();
  doc[kKeyDeviceName] = data.deviceName.c_str();
  const std::string text = toJson(doc);
  const size_t written = file.write(reinterpret_cast<const uint8_t*>(text.data()), text.size());
  file.close();
  return written > 0;
#else
  memoryStore_ = data;
  hasMemoryStore_ = true;
  return true;
#endif
}

bool AtomConfig::clear() {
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
  memoryStore_ = AtomConfigData{};
  hasMemoryStore_ = false;
  return true;
#endif
}

bool AtomConfig::setWiFi(const String& ssid, const String& pass) {
  AtomConfigData data;
  load(data);
  data.wifiSsid = ssid;
  data.wifiPass = pass;
  return save(data);
}

bool AtomConfig::setCloud(const String& serverUrl, const String& deviceToken) {
  AtomConfigData data;
  load(data);
  data.serverUrl = serverUrl;
  data.deviceToken = deviceToken;
  return save(data);
}

bool AtomConfig::setFleet(const String& fleet) {
  AtomConfigData data;
  load(data);
  data.fleet = fleet;
  return save(data);
}

bool AtomConfig::setDeviceName(const String& name) {
  AtomConfigData data;
  load(data);
  data.deviceName = name;
  return save(data);
}

bool AtomConfig::hasWiFiCredentials(const AtomConfigData& data) {
  return data.wifiSsid.length() > 0;
}

bool AtomConfig::hasCloudCredentials(const AtomConfigData& data) {
  return data.serverUrl.length() > 0 && data.deviceToken.length() > 0;
}

namespace {

// NVS keys are at most 15 characters, so states are stored under a hash of their key.
String stateSlot(const std::string& key) {
  uint32_t hash = 2166136261u;
  for (unsigned char c : key) {
    hash = (hash ^ c) * 16777619u;
  }
  char slot[12];
  snprintf(slot, sizeof(slot), "s%08lx", static_cast<unsigned long>(hash));
  return String(slot);
}

#if !defined(ESP32) && !defined(ESP8266)
std::map<std::string, std::string>& memoryStates() {
  static std::map<std::string, std::string> states;
  return states;
}
#endif

}  // namespace

bool AtomConfig::loadState(const std::string& key, std::string& json) {
#if defined(ESP32)
  Preferences prefs;
  if (!prefs.begin("atom-state", true)) return false;
  const String slot = stateSlot(key);
  const bool found = prefs.isKey(slot.c_str());
  if (found) json = prefs.getString(slot.c_str(), "").c_str();
  prefs.end();
  return found;
#elif defined(ESP8266)
  if (!LittleFS.begin()) return false;
  File file = LittleFS.open("/atom-state/" + stateSlot(key), "r");
  if (!file) return false;
  json = file.readString().c_str();
  file.close();
  return true;
#else
  const auto it = memoryStates().find(key);
  if (it == memoryStates().end()) return false;
  json = it->second;
  return true;
#endif
}

bool AtomConfig::saveState(const std::string& key, const std::string& json) {
#if defined(ESP32)
  Preferences prefs;
  if (!prefs.begin("atom-state", false)) return false;
  const bool ok = prefs.putString(stateSlot(key).c_str(), json.c_str()) > 0;
  prefs.end();
  return ok;
#elif defined(ESP8266)
  if (!LittleFS.begin()) return false;
  File file = LittleFS.open("/atom-state/" + stateSlot(key), "w");
  if (!file) return false;
  const size_t written = file.print(json.c_str());
  file.close();
  return written == json.size();
#else
  memoryStates()[key] = json;
  return true;
#endif
}

}  // namespace atom
