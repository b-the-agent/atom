#include "AtomConfig.h"

#include <map>

#if defined(ESP32)
#include <Preferences.h>
#elif defined(ESP8266)
#include <LittleFS.h>

#include "AtomJson.h"
#elif defined(__ZEPHYR__)
#include <zephyr/settings/settings.h>
#if defined(CONFIG_WIFI_CREDENTIALS)
#include <zephyr/net/wifi_credentials.h>
#endif
#endif

namespace atom {

#if defined(ESP32) || defined(ESP8266) || defined(__ZEPHYR__)
namespace {
constexpr const char* kKeyWifiSsid = "wifi_ssid";
constexpr const char* kKeyWifiPass = "wifi_pass";
constexpr const char* kKeyServerUrl = "server_url";
constexpr const char* kKeyDeviceToken = "device_token";
constexpr const char* kKeyFleet = "fleet";
constexpr const char* kKeyDeviceName = "device_name";
constexpr const char* kKeys[] = {
    kKeyWifiSsid, kKeyWifiPass, kKeyServerUrl, kKeyDeviceToken, kKeyFleet, kKeyDeviceName};

#if defined(ESP32) || defined(ESP8266)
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
#endif

#if defined(__ZEPHYR__)
// Zephyr settings live in the storage partition as "<namespace>/<key>". Boards set up before the
// SDK ran here keep their cloud credentials as atom/url and atom/token.
std::string settingName(const std::string& ns, const char* key) {
  if (ns == "atom" && strcmp(key, kKeyServerUrl) == 0) return "atom/url";
  if (ns == "atom" && strcmp(key, kKeyDeviceToken) == 0) return "atom/token";
  return ns + "/" + key;
}

bool readSetting(const std::string& name, std::string& out) {
  struct Ctx {
    std::string* out;
    bool found;
  } ctx = {&out, false};
  const int err = settings_load_subtree_direct(
      name.c_str(),
      [](const char* key, size_t len, settings_read_cb read, void* cb_arg, void* param) -> int {
        auto* c = static_cast<Ctx*>(param);
        // Only the exact name, not names below it.
        if (key && *key) return 0;
        c->out->resize(len);
        const ssize_t n = read(cb_arg, c->out->data(), len);
        c->found = n == static_cast<ssize_t>(len);
        return 0;
      },
      &ctx);
  return err == 0 && ctx.found;
}

bool writeSetting(const std::string& name, const std::string& value) {
  // An empty value deletes the setting, so an unset key reads back as missing.
  if (value.empty()) return settings_delete(name.c_str()) == 0;
  return settings_save_one(name.c_str(), value.data(), value.size()) == 0;
}

String loadString(const std::string& ns, const char* key) {
  std::string value;
  readSetting(settingName(ns, key), value);
  return String(value.c_str());
}

// Argons set up with `wifi cred add` before the SDK ran here have their network only in Zephyr's
// Wi-Fi credentials store: use the first one.
void loadStoredWiFi(AtomConfigData& out) {
#if defined(CONFIG_WIFI_CREDENTIALS)
  wifi_credentials_for_each_ssid(
      [](void* arg, const char* ssid, size_t len) {
        auto* data = static_cast<AtomConfigData*>(arg);
        if (data->wifiSsid.length() > 0) return;
        char pass[WIFI_CREDENTIALS_MAX_PASSWORD_LEN + 1] = {};
        uint8_t bssid[WIFI_MAC_ADDR_LEN];
        size_t passLen = 0;
        enum wifi_security_type type;
        uint32_t flags;
        uint8_t channel;
        uint32_t timeout;
        if (wifi_credentials_get_by_ssid_personal(
                ssid, len, &type, bssid, sizeof(bssid), pass, sizeof(pass) - 1, &passLen, &flags, &channel,
                &timeout) != 0) {
          return;
        }
        data->wifiSsid = String(std::string(ssid, len).c_str());
        data->wifiPass = String(std::string(pass, passLen).c_str());
      },
      &out);
#else
  (void)out;
#endif
}
#endif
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
#elif defined(__ZEPHYR__)
AtomConfig::AtomConfig(const char* nvsNamespace) : ns_(nvsNamespace ? nvsNamespace : "atom") {}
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
#elif defined(__ZEPHYR__)
  out.wifiSsid = loadString(ns_, kKeyWifiSsid);
  out.wifiPass = loadString(ns_, kKeyWifiPass);
  out.serverUrl = loadString(ns_, kKeyServerUrl);
  out.deviceToken = loadString(ns_, kKeyDeviceToken);
  out.fleet = loadString(ns_, kKeyFleet);
  out.deviceName = loadString(ns_, kKeyDeviceName);
  if (out.wifiSsid.length() == 0) loadStoredWiFi(out);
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
#elif defined(__ZEPHYR__)
  const String* values[] = {
      &data.wifiSsid, &data.wifiPass, &data.serverUrl, &data.deviceToken, &data.fleet,
      &data.deviceName};
  bool ok = true;
  for (size_t i = 0; i < sizeof(kKeys) / sizeof(kKeys[0]); ++i) {
    ok = writeSetting(settingName(ns_, kKeys[i]), values[i]->c_str()) && ok;
  }
  return ok;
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
#elif defined(__ZEPHYR__)
  return save(AtomConfigData{});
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

#if !defined(ESP32) && !defined(ESP8266) && !defined(__ZEPHYR__)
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
#elif defined(__ZEPHYR__)
  return readSetting(std::string("atom-state/") + stateSlot(key).c_str(), json);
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
#elif defined(__ZEPHYR__)
  return settings_save_one(
             (std::string("atom-state/") + stateSlot(key).c_str()).c_str(),
             json.data(),
             json.size()) == 0;
#else
  memoryStates()[key] = json;
  return true;
#endif
}

}  // namespace atom
