#include "DeviceOSClient.h"

#include <algorithm>

namespace deviceos {

DeviceOSClient::DeviceOSClient() = default;

void DeviceOSClient::begin(const DeviceOSOptions& options) {
  options_ = options;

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

  wifi_->begin(
      defaults,
      options_.autoStartPortalIfUnconfigured,
      options_.enableSerialCli,
      options_.cliStream);
}

void DeviceOSClient::loop() {
  if (!wifi_) {
    return;
  }

  wifi_->loop();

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

  if (!wsStarted_) {
    startWebSocketIfReady();
  }

  if (wsStarted_) {
    ws_.loop();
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
}

void DeviceOSClient::stopWebSocket() {
  if (!wsStarted_) return;
  ws_.disconnect();
  wsStarted_ = false;
  if (wsConnected_) {
    wsConnected_ = false;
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
      sendHelloAndResubscribe();
      if (onConnectedCb_) {
        onConnectedCb_();
      }
      break;

    case WStype_DISCONNECTED:
      if (wsConnected_) {
        wsConnected_ = false;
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
      const auto it = functions_.find(frame.functionCall.name);
      if (it == functions_.end()) {
        sendRawFrame(buildFunctionResultFrame(
            frame.functionCall.callId,
            -1,
            "unknown function: " + frame.functionCall.name));
        return;
      }
      const int rc = it->second(String(frame.functionCall.arg.c_str()));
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
        sendRawFrame(buildOtaStatusFrame(
            frame.otaUpdate.deploymentId, "failed", 0, "OTA disabled on device"));
        break;
      }
      if (otaInProgress_ || hasPendingOta_ || otaRebootAtMs_ != 0) {
        sendRawFrame(buildOtaStatusFrame(
            frame.otaUpdate.deploymentId, "failed", 0, "OTA already in progress"));
        break;
      }
      pendingOta_ = frame.otaUpdate;
      hasPendingOta_ = true;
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
  const DeviceOSConfigData& cfg = wifi_->config();

  auto progressCb = [this](const OtaProgress& p) {
    sendRawFrame(buildOtaStatusFrame(p.deploymentId, p.status, p.progress, p.error));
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
    // Allow loop() to pump WebSocket traffic briefly so the "rebooting" frame flushes
    // over TCP before calling ESP.restart().
    otaRebootAtMs_ = millis() + 500;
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
      std::string(options_.firmwareVersion.c_str())));

  for (const auto& sub : subscriptions_) {
    sendRawFrame(buildSubscribeFrame(sub.prefix, sub.fleet));
  }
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

}  // namespace deviceos
