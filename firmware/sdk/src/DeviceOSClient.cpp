#include "DeviceOSClient.h"

#include <algorithm>

#ifdef ESP32
#include <esp_system.h>
#include <esp_timer.h>
#endif
#ifdef ESP8266
#include <Ticker.h>
#endif

namespace deviceos {

namespace {

constexpr size_t kMaxWatches = 16;

uint32_t randomWord() {
#if defined(ESP32)
  return esp_random();
#elif defined(ESP8266)
  return ESP.random();
#else
  return static_cast<uint32_t>(random(0x7FFFFFFF)) ^ (micros() << 16);
#endif
}

String resetReason() {
#if defined(ESP32)
  switch (esp_reset_reason()) {
    case ESP_RST_POWERON:
      return "power_on";
    case ESP_RST_EXT:
      return "external";
    case ESP_RST_SW:
      return "software";
    case ESP_RST_PANIC:
      return "panic";
    case ESP_RST_INT_WDT:
      return "interrupt_watchdog";
    case ESP_RST_TASK_WDT:
      return "task_watchdog";
    case ESP_RST_WDT:
      return "watchdog";
    case ESP_RST_DEEPSLEEP:
      return "deep_sleep";
    case ESP_RST_BROWNOUT:
      return "brownout";
    case ESP_RST_SDIO:
      return "sdio";
    default:
      return "unknown";
  }
#elif defined(ESP8266)
  return ESP.getResetReason();
#else
  return "";
#endif
}

uint32_t uptimeSeconds() {
#if defined(ESP32)
  return static_cast<uint32_t>(esp_timer_get_time() / 1000000);
#elif defined(ESP8266)
  return static_cast<uint32_t>(micros64() / 1000000);
#else
  return millis() / 1000;
#endif
}

constexpr uint32_t kLedThreadPeriodMs = 10;

// Particle's system thread for the LED: it keeps animating through delay() and long work in
// loop(). ESP32 runs a FreeRTOS task above loop()'s priority; the ESP8266 runs a timer that
// fires whenever the sketch yields (delay(), yield(), the end of loop()).
void startLedThread(const StatusDisplay& display) {
  static bool started = false;
  if (started || !display.threadSafe()) return;
  started = true;
#if defined(ESP32)
  xTaskCreate(
      [](void*) {
        for (;;) {
          LEDService::instance().update(millis());
          vTaskDelay(pdMS_TO_TICKS(kLedThreadPeriodMs));
        }
      },
      "atom-led",
      3072,
      nullptr,
      2,
      nullptr);
#elif defined(ESP8266)
  static Ticker ticker;
  ticker.attach_ms(kLedThreadPeriodMs, []() { LEDService::instance().update(millis()); });
#endif
}

}  // namespace

DeviceOSClient::DeviceOSClient() = default;

void DeviceOSClient::begin(StatusDisplay& statusDisplay, const DeviceOSOptions& options) {
  options_ = options;
  LEDService::instance().begin(statusDisplay);
  startLedThread(statusDisplay);

  if (wifi_) {
    delete wifi_;
  }
  wifi_ = new DeviceOSWiFi(options_.nvsNamespace);

  DeviceOSConfigData defaults;
  defaults.wifiSsid = options_.defaultWifiSsid;
  defaults.wifiPass = options_.defaultWifiPass;
  defaults.serverUrl = options_.defaultServerUrl;
  defaults.deviceToken = options_.defaultDeviceToken;
  defaults.fleet = options_.defaultFleet;
  defaults.deviceName = options_.defaultDeviceName;

  DeviceOSCliHooks hooks;
  hooks.onPublish = [this](const String& name, const String& data) {
    return this->publish(name, data);
  };
  hooks.isCloudConnected = [this]() { return this->isConnected(); };
  hooks.onCloudConfigChanged = [this]() { this->stopWebSocket(); };
  wifi_->setCliHooks(hooks);

  beginTelemetry();

  wifi_->begin(
      defaults,
      options_.autoStartPortalIfUnconfigured,
      options_.enableSerialCli,
      options_.cliStream);
  trackWiFiTelemetry();
  showStatus();
}

void DeviceOSClient::loop() {
  if (!wifi_) {
    return;
  }

  const uint32_t loopStartMs = millis();
  if (lastLoopMs_ != 0) {
    loopMaxMs_ = std::max(loopMaxMs_, loopStartMs - lastLoopMs_);
  }
  lastLoopMs_ = loopStartMs;
  showStatus();

  if (telemetry_.enabled() && options_.telemetrySampleMs > 0 &&
      loopStartMs - lastSampleMs_ >= options_.telemetrySampleMs) {
    lastSampleMs_ = loopStartMs;
    sampleTelemetry();
  }

  if (scopeEnabled_ && telemetry_.enabled() &&
      loopStartMs - lastScopeMs_ >= options_.scopeTickMs) {
    lastScopeMs_ = loopStartMs;
    scope_.tick(telemetry_, loopStartMs, options_.scopeTickMs);
  }

  wifi_->loop();
  trackWiFiTelemetry();

  if (otaRebootAtMs_ != 0 && static_cast<int32_t>(millis() - otaRebootAtMs_) >= 0) {
    otaRebootAtMs_ = 0;
#ifdef ESP32
    ESP.restart();
#else
    wifi_->reboot();
#endif
    return;
  }

  if (wifi_->isPortalActive() || !wifi_->isWiFiConnected()) {
    if (wsStarted_) {
      stopWebSocket();
    }
    return;
  }

  if (!wsStarted_ && otaRebootAtMs_ == 0) {
    startWebSocketIfReady();
  }

  if (wsStarted_) {
    ws_.loop();
  }

  if (wsConnected_ && telemetry_.enabled()) {
    flushTelemetry(millis());
  }

  if (otaRebootAtMs_ != 0) {
    return;
  }

  if (hasPendingOta_ && !otaInProgress_) {
    const OtaUpdate ota = pendingOta_;
    hasPendingOta_ = false;
    runPendingOta(ota);
    return;
  }

  if (wsConnected_) {
    const uint32_t now = millis();
    if (options_.variableSyncIntervalMs > 0 &&
        now - lastVarSyncMs_ >= options_.variableSyncIntervalMs) {
      lastVarSyncMs_ = now;
      syncVariables(false);
    }
    if (options_.heartbeatIntervalMs > 0 &&
        now - lastPingMs_ >= options_.heartbeatIntervalMs) {
      lastPingMs_ = now;
      sendRawFrame(buildPingFrame());
    }
  }
}

bool DeviceOSClient::variable(const String& key, int* ptr) {
  if (!ptr || key.length() == 0) return false;
  return variable(key, [ptr]() -> DeviceValue { return DeviceValue(*ptr); });
}

bool DeviceOSClient::variable(const String& key, float* ptr) {
  if (!ptr || key.length() == 0) return false;
  return variable(key, [ptr]() -> DeviceValue { return DeviceValue(*ptr); });
}

bool DeviceOSClient::variable(const String& key, double* ptr) {
  if (!ptr || key.length() == 0) return false;
  return variable(key, [ptr]() -> DeviceValue { return DeviceValue(*ptr); });
}

bool DeviceOSClient::variable(const String& key, bool* ptr) {
  if (!ptr || key.length() == 0) return false;
  return variable(key, [ptr]() -> DeviceValue { return DeviceValue(*ptr); });
}

bool DeviceOSClient::variable(const String& key, String* ptr) {
  if (!ptr || key.length() == 0) return false;
  return variable(key, [ptr]() -> DeviceValue { return DeviceValue(std::string(ptr->c_str())); });
}

bool DeviceOSClient::variable(const String& key, VariableGetter getter) {
  if (!getter || key.length() == 0) return false;
  VariableBinding binding;
  binding.getter = std::move(getter);
  variables_[std::string(key.c_str())] = std::move(binding);
  return true;
}

bool DeviceOSClient::setVariable(const String& key, const DeviceValue& value) {
  if (key.length() == 0) return false;
  const std::string k(key.c_str());
  directVariables_[k] = value;

  // Keep the periodic sync from re-sending a value we're pushing right now.
  auto binding = variables_.find(k);
  if (binding != variables_.end()) {
    binding->second.lastSent = value;
    binding->second.hasLastSent = true;
  }

  if (wsConnected_) {
    return sendRawFrame(buildVariableSetFrame(k, value));
  }
  return true;
}

bool DeviceOSClient::function(const String& name, FunctionHandler handler) {
  if (!handler || name.length() == 0) return false;
  functions_[std::string(name.c_str())] = std::move(handler);
  return true;
}

bool DeviceOSClient::publish(
    const String& name,
    const String& data,
    const String& fleet,
    bool isPrivate) {
  if (!wsConnected_ || name.length() == 0) {
    return false;
  }
  const std::string effectiveFleet =
      fleet.length() > 0 ? std::string(fleet.c_str())
                         : (wifi_ ? std::string(wifi_->config().fleet.c_str()) : std::string());

  return sendRawFrame(buildPublishFrame(
      std::string(name.c_str()),
      std::string(data.c_str()),
      effectiveFleet,
      isPrivate));
}

bool DeviceOSClient::subscribe(const String& prefix, EventCallback callback, const String& fleet) {
  if (!callback) return false;
  Subscription sub;
  sub.prefix = std::string(prefix.c_str());
  sub.fleet = std::string(fleet.c_str());
  sub.callback = std::move(callback);

  bool replaced = false;
  for (auto& existing : subscriptions_) {
    if (existing.prefix == sub.prefix) {
      existing = sub;
      replaced = true;
      break;
    }
  }
  if (!replaced) {
    subscriptions_.push_back(std::move(sub));
  }

  if (wsConnected_) {
    return sendRawFrame(buildSubscribeFrame(
        std::string(prefix.c_str()),
        std::string(fleet.c_str())));
  }
  return true;
}

bool DeviceOSClient::unsubscribe(const String& prefix) {
  const std::string target(prefix.c_str());
  subscriptions_.erase(
      std::remove_if(
          subscriptions_.begin(),
          subscriptions_.end(),
          [&target](const Subscription& s) { return s.prefix == target; }),
      subscriptions_.end());

  if (wsConnected_) {
    return sendRawFrame(buildUnsubscribeFrame(target));
  }
  return true;
}

bool DeviceOSClient::watch(const char* channel, const char* field, WatchFn fn) {
  if (!channel || !*channel || !field || !*field || !fn || watches_.size() >= kMaxWatches) {
    return false;
  }
  watches_.push_back(Watch{channel, field, std::move(fn)});
  return true;
}

bool DeviceOSClient::setWiFi(const String& ssid, const String& pass) {
  if (!wifi_) return false;
  stopWebSocket();
  return wifi_->setWiFi(ssid, pass);
}

bool DeviceOSClient::setCloud(const String& url, const String& token) {
  if (!wifi_) return false;
  stopWebSocket();
  return wifi_->setCloud(url, token);
}

bool DeviceOSClient::clearCredentials() {
  if (!wifi_) return false;
  stopWebSocket();
  return wifi_->clearCredentials();
}

void DeviceOSClient::startSetupPortal() {
  if (!wifi_) return;
  stopWebSocket();
  wifi_->startSetupPortal();
}

void DeviceOSClient::stopSetupPortal() {
  if (!wifi_) return;
  wifi_->stopSetupPortal();
}

void DeviceOSClient::startWebSocketIfReady() {
  if (!wifi_) return;
  const DeviceOSConfigData& cfg = wifi_->config();
  if (!DeviceOSConfig::hasCloudCredentials(cfg)) {
    return;
  }

  const ParsedServerURL parsed = parseServerUrl(
      std::string(cfg.serverUrl.c_str()),
      std::string(cfg.deviceToken.c_str()));

  if (!parsed.valid) {
    if (options_.cliStream) {
      options_.cliStream->print(F("[DeviceOS] Invalid server URL: "));
      options_.cliStream->println(parsed.error.c_str());
    }
    return;
  }

  if (options_.cliStream) {
    options_.cliStream->print(F("[DeviceOS] Connecting WS to "));
    options_.cliStream->print(parsed.ssl ? F("wss://") : F("ws://"));
    options_.cliStream->print(parsed.host.c_str());
    options_.cliStream->print(':');
    options_.cliStream->println(parsed.port);
  }

  ws_.onEvent([this](WStype_t type, uint8_t* payload, size_t length) {
    this->handleWebSocketEvent(type, payload, length);
  });
  ws_.setReconnectInterval(5000);

  if (parsed.ssl) {
#if defined(HAS_SSL)
#ifdef SSL_AXTLS
    ws_.beginSSL(parsed.host.c_str(), parsed.port, parsed.wsPath.c_str(), "", "");
#else
    ws_.beginSSL(parsed.host.c_str(), parsed.port, parsed.wsPath.c_str(), nullptr, "");
#endif
#else
    if (options_.cliStream) {
      options_.cliStream->println(F("[DeviceOS] SSL/TLS WebSocket is not enabled on this target."));
    }
    return;
#endif
  } else {
    ws_.begin(parsed.host.c_str(), parsed.port, parsed.wsPath.c_str(), "");
  }
  wsStarted_ = true;
  serverHost_ = parsed.host;
  serverPort_ = parsed.port;
  serverTls_ = parsed.ssl;
  startCloudConnectSpan();
}

void DeviceOSClient::stopWebSocket() {
  if (!wsStarted_) return;
  ws_.disconnect();
  wsStarted_ = false;
  flushing_ = false;
  if (cloudSpan_.active()) {
    cloudSpan_.fail("connection stopped").end();
  }
  if (wsConnected_) {
    wsConnected_ = false;
    telemetry_.log(LogLevel::Warn, "cloud disconnected");
    if (onDisconnectedCb_) {
      onDisconnectedCb_();
    }
  }
}

void DeviceOSClient::handleWebSocketEvent(WStype_t type, uint8_t* payload, size_t length) {
  switch (type) {
    case WStype_CONNECTED:
      wsConnected_ = true;
      lastVarSyncMs_ = millis();
      lastPingMs_ = millis();
      if (options_.cliStream) {
        options_.cliStream->println(F("[DeviceOS] Cloud WebSocket connected."));
      }
      cloudSpan_.ok().end();
      sendHelloAndResubscribe();
      if (!pendingOtaStatus_.empty()) {
        sendRawFrame(pendingOtaStatus_);
        pendingOtaStatus_.clear();
      }
      flushing_ = true;
      if (onConnectedCb_) {
        onConnectedCb_();
      }
      break;

    case WStype_DISCONNECTED:
      if (wsConnected_) {
        wsConnected_ = false;
        flushing_ = false;
        telemetry_.log(LogLevel::Warn, "cloud disconnected");
        // The WebSocket library reconnects on its own; time that as a new cloud.connect.
        startCloudConnectSpan();
        if (options_.cliStream) {
          options_.cliStream->println(F("[DeviceOS] Cloud WebSocket disconnected."));
        }
        if (onDisconnectedCb_) {
          onDisconnectedCb_();
        }
      }
      break;

    case WStype_TEXT:
      if (payload && length > 0) {
        handleIncomingText(std::string(reinterpret_cast<const char*>(payload), length));
      }
      break;

    default:
      break;
  }
}

void DeviceOSClient::handleIncomingText(const std::string& text) {
  IncomingFrame frame;
  if (!parseIncomingFrame(text, frame)) {
    return;
  }

  switch (frame.type) {
    case IncomingFrameType::Connected:
      break;

    case IncomingFrameType::Event:
      for (const auto& sub : subscriptions_) {
        if (!sub.fleet.empty() && frame.event.fleet != sub.fleet) {
          continue;
        }
        if (matchEventPrefix(sub.prefix, frame.event.name)) {
          sub.callback(frame.event);
        }
      }
      break;

    case IncomingFrameType::FunctionCall: {
      TelemetrySpan span = telemetry_.startSpan(
          "function " + frame.functionCall.name, &frame.functionCall.traceparent);
      span.set("function.name", frame.functionCall.name);
      const auto it = functions_.find(frame.functionCall.name);
      if (it == functions_.end()) {
        const std::string error = "unknown function: " + frame.functionCall.name;
        span.fail(error);
        sendRawFrame(buildFunctionResultFrame(frame.functionCall.callId, -1, error));
        return;
      }
      const int rc = it->second(String(frame.functionCall.arg.c_str()));
      span.set("function.return_value", rc).ok();
      sendRawFrame(buildFunctionResultFrame(frame.functionCall.callId, rc));
      break;
    }

    case IncomingFrameType::Error:
      if (options_.cliStream) {
        options_.cliStream->print(F("[DeviceOS] Server error: "));
        options_.cliStream->println(frame.errorMessage.c_str());
      }
      break;

    case IncomingFrameType::OtaUpdate:
      if (!options_.enableOta) {
        startOtaSpan(frame.otaUpdate).fail("OTA disabled on device");
        sendRawFrame(buildOtaStatusFrame(
            frame.otaUpdate.deploymentId, "failed", 0, "OTA disabled on device"));
        break;
      }
      if (otaInProgress_ || hasPendingOta_ || otaRebootAtMs_ != 0) {
        startOtaSpan(frame.otaUpdate).fail("OTA already in progress");
        sendRawFrame(buildOtaStatusFrame(
            frame.otaUpdate.deploymentId, "failed", 0, "OTA already in progress"));
        break;
      }
      pendingOta_ = frame.otaUpdate;
      hasPendingOta_ = true;
      break;

    case IncomingFrameType::InfoRequest:
      sendRawFrame(buildDeviceInfoFrame(collectInfo(true)));
      break;

    case IncomingFrameType::Presence:
    case IncomingFrameType::Pong:
    case IncomingFrameType::Unknown:
      break;
  }
}

void DeviceOSClient::runPendingOta(const OtaUpdate& ota) {
  if (!wifi_) {
    return;
  }

  otaInProgress_ = true;
  // Stays on through the reboot after a successful update.
  LEDService::instance().startSignal(LED_SIGNAL_FIRMWARE_UPDATE);
  TelemetrySpan span = startOtaSpan(ota);
  const DeviceOSConfigData& cfg = wifi_->config();

#ifdef ESP8266
  // The download's TLS session needs ~20 KB, which doesn't fit beside the WebSocket's on the
  // ESP8266, so the socket closes for the download. Atom completes the deployment when the device
  // says hello on the new version; a failure is reported after the socket reconnects.
  sendRawFrame(buildOtaStatusFrame(ota.deploymentId, "downloading", 0, ""));
  stopWebSocket();
#endif

  auto progressCb = [this](const OtaProgress& p) {
    const std::string frame = buildOtaStatusFrame(p.deploymentId, p.status, p.progress, p.error);
    if (!sendRawFrame(frame) && p.status == "failed") {
      pendingOtaStatus_ = frame;
    }
    if (onOtaProgressCb_) {
      onOtaProgressCb_(p);
    }
  };

  const DeviceOSOTA::Result res = DeviceOSOTA::performUpdate(
      ota,
      std::string(cfg.serverUrl.c_str()),
      std::string(cfg.deviceToken.c_str()),
      progressCb,
      options_.cliStream);

  otaInProgress_ = false;
  if (res.ok) {
    span.ok();
  } else {
    span.fail(res.error);
    LEDService::instance().stopSignal(LED_SIGNAL_FIRMWARE_UPDATE);
  }
  span.end();

  if (res.ok) {
    // Allow loop() to pump WebSocket traffic briefly so the "rebooting" frame flushes
    // over TCP before calling ESP.restart().
    otaRebootAtMs_ = millis() + 500;
    // Send the ota.update span before the reboot clears RAM.
    flushing_ = true;
  }
}

void DeviceOSClient::sendHelloAndResubscribe() {
  std::map<std::string, DeviceValue> snapshot = directVariables_;
  for (auto& kv : variables_) {
    const DeviceValue current = kv.second.getter();
    kv.second.lastSent = current;
    kv.second.hasLastSent = true;
    snapshot[kv.first] = current;
  }

  std::vector<std::string> fnNames;
  fnNames.reserve(functions_.size());
  for (const auto& kv : functions_) {
    fnNames.push_back(kv.first);
  }

  sendRawFrame(buildHelloFrame(
      snapshot,
      fnNames,
      std::string(options_.firmwareVersion.c_str()),
      collectInfo(false)));

  for (const auto& sub : subscriptions_) {
    sendRawFrame(buildSubscribeFrame(sub.prefix, sub.fleet));
  }
}

std::map<std::string, DeviceValue> DeviceOSClient::collectInfo(bool withVitals) {
  std::map<std::string, DeviceValue> info;
  const String reason = resetReason();
  if (reason.length() > 0) info["reset_reason"] = DeviceValue(reason.c_str());
#if defined(ESP32)
  info["chip"] = DeviceValue(ESP.getChipModel());
  info["chip_revision"] = DeviceValue(static_cast<int>(ESP.getChipRevision()));
  info["cores"] = DeviceValue(static_cast<int>(ESP.getChipCores()));
  info["cpu_mhz"] = DeviceValue(ESP.getCpuFreqMHz());
  info["flash_bytes"] = DeviceValue(ESP.getFlashChipSize());
  info["heap_total"] = DeviceValue(ESP.getHeapSize());
  info["sdk"] = DeviceValue(ESP.getSdkVersion());
#elif defined(ESP8266)
  info["chip"] = DeviceValue("ESP8266");
  info["cpu_mhz"] = DeviceValue(static_cast<int>(ESP.getCpuFreqMHz()));
  info["flash_bytes"] = DeviceValue(ESP.getFlashChipRealSize());
  info["sdk"] = DeviceValue(ESP.getSdkVersion());
#endif
#ifdef DEVICEOS_HAS_WIFI
  info["mac"] = DeviceValue(WiFi.macAddress().c_str());
  if (wifi_ && wifi_->isWiFiConnected()) {
    info["ip"] = DeviceValue(wifi_->localIP().c_str());
    info["ssid"] = DeviceValue(WiFi.SSID().c_str());
  }
#endif
  if (withVitals) {
#if defined(ESP32) || defined(ESP8266)
    info["heap_free"] = DeviceValue(ESP.getFreeHeap());
#endif
#ifdef ESP32
    info["heap_min"] = DeviceValue(ESP.getMinFreeHeap());
#endif
    if (wifi_ && wifi_->isWiFiConnected()) {
      info["rssi"] = DeviceValue(static_cast<int>(wifi_->rssi()));
    }
    info["uptime_s"] = DeviceValue(uptimeSeconds());
  }
  return info;
}

void DeviceOSClient::syncVariables(bool forceAll) {
  if (!wsConnected_) return;

  for (auto& kv : variables_) {
    const DeviceValue current = kv.second.getter();
    if (forceAll || !kv.second.hasLastSent || current != kv.second.lastSent) {
      kv.second.lastSent = current;
      kv.second.hasLastSent = true;
      sendRawFrame(buildVariableSetFrame(kv.first, current));
    }
  }
}

bool DeviceOSClient::sendRawFrame(const std::string& json) {
  if (!wsConnected_) return false;
  return ws_.sendTXT(json.c_str(), json.length());
}

void DeviceOSClient::beginTelemetry() {
  wifiSpan_.end();
  cloudSpan_.end();
  if (!options_.enableTelemetry) {
    telemetry_.begin(Telemetry::Limits(), nullptr, nullptr);
    return;
  }
  Telemetry::Limits limits;
  limits.spans = options_.telemetrySpanCapacity;
  limits.logs = options_.telemetryLogCapacity;
  limits.records = options_.telemetryRecordCapacity;
  telemetry_.begin(limits, []() { return static_cast<uint32_t>(millis()); }, randomWord);

  const String reason = resetReason();
  String body = "boot firmware " + options_.firmwareVersion;
  TelemetryAttrs attrs;
  attrs.emplace_back("firmware.version", DeviceValue(options_.firmwareVersion.c_str()));
  if (reason.length() > 0) {
    body += ", reset reason " + reason;
    attrs.emplace_back("reset.reason", DeviceValue(reason.c_str()));
  }
  telemetry_.log(LogLevel::Info, body.c_str(), attrs);
  if (scopeEnabled_) startScope();
}

DeviceOSClient& DeviceOSClient::scope() {
  scopeEnabled_ = true;
  if (telemetry_.enabled()) startScope();
  return *this;
}

void DeviceOSClient::startScope() {
  if (!DeviceOSScope::supported()) {
    telemetry_.log(LogLevel::Warn, "scope() is not supported on this chip");
    return;
  }
  scope_.begin();
}

void DeviceOSClient::trackWiFiTelemetry() {
  if (!wifi_ || !telemetry_.enabled()) return;
  const bool up = wifi_->isWiFiConnected();
  if (up && !wifiWasUp_ && wifiSpan_.active()) {
#ifdef DEVICEOS_HAS_WIFI
    wifiSpan_.set("wifi.rssi", static_cast<int>(WiFi.RSSI()));
    wifiSpan_.set("wifi.channel", static_cast<int>(WiFi.channel()));
#endif
    wifiSpan_.ok().end();
  } else if (!up && wifiWasUp_) {
    telemetry_.log(LogLevel::Warn, "wifi disconnected");
  }
  wifiWasUp_ = up;

  if (wifi_->isPortalActive()) {
    if (wifiSpan_.active()) wifiSpan_.fail("setup portal started").end();
    return;
  }
  if (!up && !wifiSpan_.active() && DeviceOSConfig::hasWiFiCredentials(wifi_->config())) {
    wifiSpan_ = telemetry_.startSpan("wifi.connect", nullptr, true);
  }
}

void DeviceOSClient::startCloudConnectSpan() {
  if (cloudSpan_.active()) {
    cloudSpan_.fail("restarted").end();
  }
  cloudSpan_ = telemetry_.startSpan("cloud.connect", nullptr, true);
  cloudSpan_.set("server.address", serverHost_);
  cloudSpan_.set("server.port", static_cast<int>(serverPort_));
  cloudSpan_.set("tls", serverTls_);
}

TelemetrySpan DeviceOSClient::startOtaSpan(const OtaUpdate& ota) {
  TelemetrySpan span = telemetry_.startSpan("ota.update", &ota.traceparent);
  span.set("ota.version", ota.version);
  span.set("ota.size_bytes", DeviceValue(static_cast<long long>(ota.sizeBytes)));
  span.set("ota.deployment_id", DeviceValue(static_cast<long long>(ota.deploymentId)));
  return span;
}

void DeviceOSClient::sampleTelemetry() {
  {
    TelemetryRecord sys = telemetry_.record("sys");
#if defined(ESP32) || defined(ESP8266)
    sys.set("heap_free", ESP.getFreeHeap());
#endif
#ifdef ESP32
    sys.set("heap_min", ESP.getMinFreeHeap());
#endif
    if (wifi_ && wifi_->isWiFiConnected()) {
      sys.set("rssi", wifi_->rssi());
    }
    sys.set("uptime_s", uptimeSeconds());
    sys.set("loop_max_ms", loopMaxMs_);
    loopMaxMs_ = 0;
    for (const Watch& w : watches_) {
      if (w.channel == "sys") sys.set(w.field.c_str(), w.fn());
    }
  }

  // One record per distinct watch channel, each channel handled at its first appearance.
  for (size_t i = 0; i < watches_.size(); ++i) {
    const std::string& channel = watches_[i].channel;
    if (channel == "sys") continue;
    bool seen = false;
    for (size_t k = 0; k < i && !seen; ++k) {
      seen = watches_[k].channel == channel;
    }
    if (seen) continue;
    TelemetryRecord record = telemetry_.record(channel.c_str());
    for (size_t j = i; j < watches_.size(); ++j) {
      if (watches_[j].channel == channel) {
        record.set(watches_[j].field.c_str(), watches_[j].fn());
      }
    }
  }
}

// Shows the connection state as one system signal, as Particle does, and redraws the LED.
void DeviceOSClient::showStatus() {
  LEDSignal next = LED_SIGNAL_NETWORK_CONNECTED;
  if (wifi_->isPortalActive()) {
    next = LED_SIGNAL_LISTENING_MODE;
  } else if (!DeviceOSConfig::hasWiFiCredentials(wifi_->config())) {
    next = LED_SIGNAL_NETWORK_OFF;
  } else if (!wifi_->isWiFiConnected()) {
    next = LED_SIGNAL_NETWORK_CONNECTING;
  } else if (wsConnected_) {
    next = LED_SIGNAL_CLOUD_CONNECTED;
  } else if (wsStarted_) {
    next = LED_SIGNAL_CLOUD_CONNECTING;
  }
  LEDService& led = LEDService::instance();
  if (next != statusSignal_) {
    if (statusSignal_ != LED_SIGNAL_COUNT) led.stopSignal(statusSignal_);
    led.startSignal(next);
    statusSignal_ = next;
  }
  led.update(millis());
}

// Sends at most one frame per loop() pass so a backlog never stalls the sketch.
void DeviceOSClient::flushTelemetry(uint32_t now) {
  // A buffer half full (a busy scope() or a fast log() loop) flushes early instead of dropping.
  const auto halfFull = [](const TelemetryRing& ring) { return ring.size() * 2 >= ring.capacity(); };
  if (!flushing_) {
    if (now - lastFlushMs_ < options_.telemetryFlushMs && !halfFull(telemetry_.spans()) &&
        !halfFull(telemetry_.logs()) && !halfFull(telemetry_.records())) {
      return;
    }
    flushing_ = true;
    lastFlushMs_ = now;
  }
  TelemetryFrame frame;
  if (!telemetry_.nextFrame(now, options_.telemetryMaxFrameBytes, frame)) {
    flushing_ = false;
    return;
  }
  if (sendRawFrame(frame.json)) {
    telemetry_.ack(frame);
  } else {
    flushing_ = false;
  }
}

}  // namespace deviceos
