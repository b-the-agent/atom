#include "DeviceOSProtocol.h"

#include <ArduinoJson.h>

#include <algorithm>
#include <cctype>
#include <cmath>
#include <cstdio>
#include <cstdlib>

namespace deviceos {

namespace {

std::string trimWhitespace(const std::string& input) {
  size_t start = 0;
  while (start < input.size() && std::isspace(static_cast<unsigned char>(input[start]))) {
    ++start;
  }
  size_t end = input.size();
  while (end > start && std::isspace(static_cast<unsigned char>(input[end - 1]))) {
    --end;
  }
  return input.substr(start, end - start);
}

std::string toLowerAscii(std::string s) {
  std::transform(s.begin(), s.end(), s.begin(), [](unsigned char c) {
    return static_cast<char>(std::tolower(c));
  });
  return s;
}

std::string urlEncode(const std::string& value) {
  std::string encoded;
  encoded.reserve(value.size());
  for (unsigned char c : value) {
    if (std::isalnum(c) || c == '-' || c == '_' || c == '.' || c == '~') {
      encoded.push_back(static_cast<char>(c));
    } else {
      char buf[4];
      std::snprintf(buf, sizeof(buf), "%%%02X", c);
      encoded.append(buf);
    }
  }
  return encoded;
}

template <typename TProxy>
void writeDeviceValue(TProxy dst, const DeviceValue& value) {
  switch (value.type) {
    case ValueType::Null:
      dst = nullptr;
      break;
    case ValueType::Int:
      dst = value.intVal;
      break;
    case ValueType::Double:
      if (std::isnan(value.doubleVal) || std::isinf(value.doubleVal)) {
        dst = 0.0;
      } else {
        dst = value.doubleVal;
      }
      break;
    case ValueType::Bool:
      dst = value.boolVal;
      break;
    case ValueType::String:
      dst = value.stringVal;
      break;
  }
}

}  // namespace

bool DeviceValue::operator==(const DeviceValue& other) const {
  if (type != other.type) {
    return false;
  }
  switch (type) {
    case ValueType::Null:
      return true;
    case ValueType::Int:
      return intVal == other.intVal;
    case ValueType::Double:
      return std::fabs(doubleVal - other.doubleVal) < 1e-6;
    case ValueType::Bool:
      return boolVal == other.boolVal;
    case ValueType::String:
      return stringVal == other.stringVal;
  }
  return false;
}

ParsedServerURL parseServerUrl(const std::string& serverUrl, const std::string& token) {
  ParsedServerURL result;
  std::string raw = trimWhitespace(serverUrl);
  if (raw.empty()) {
    result.error = "server URL is empty";
    return result;
  }

  std::string scheme = "http";
  size_t pos = raw.find("://");
  std::string remainder = raw;
  if (pos != std::string::npos) {
    scheme = toLowerAscii(raw.substr(0, pos));
    remainder = raw.substr(pos + 3);
  }

  if (scheme == "https" || scheme == "wss") {
    result.ssl = true;
    result.port = 443;
  } else if (scheme == "http" || scheme == "ws") {
    result.ssl = false;
    result.port = 80;
  } else {
    result.error = "unsupported URL scheme: " + scheme;
    return result;
  }

  size_t pathStart = remainder.find('/');
  std::string authority = (pathStart == std::string::npos) ? remainder : remainder.substr(0, pathStart);
  std::string basePath = (pathStart == std::string::npos) ? "" : remainder.substr(pathStart);

  // Strip query/fragment from basePath if present.
  size_t queryPos = basePath.find_first_of("?#");
  if (queryPos != std::string::npos) {
    basePath = basePath.substr(0, queryPos);
  }
  while (!basePath.empty() && basePath.back() == '/') {
    basePath.pop_back();
  }

  if (authority.empty()) {
    result.error = "missing host in server URL";
    return result;
  }

  // Handle optional IPv6 bracketed host or host:port.
  std::string host;
  std::string portStr;
  if (authority.front() == '[') {
    size_t closeBracket = authority.find(']');
    if (closeBracket == std::string::npos) {
      result.error = "malformed IPv6 host";
      return result;
    }
    host = authority.substr(1, closeBracket - 1);
    if (closeBracket + 1 < authority.size()) {
      if (authority[closeBracket + 1] != ':') {
        result.error = "unexpected characters after IPv6 host";
        return result;
      }
      portStr = authority.substr(closeBracket + 2);
    }
  } else {
    size_t colonPos = authority.rfind(':');
    if (colonPos != std::string::npos) {
      host = authority.substr(0, colonPos);
      portStr = authority.substr(colonPos + 1);
    } else {
      host = authority;
    }
  }

  if (host.empty()) {
    result.error = "empty host in server URL";
    return result;
  }

  if (!portStr.empty()) {
    long parsedPort = 0;
    for (char c : portStr) {
      if (!std::isdigit(static_cast<unsigned char>(c))) {
        result.error = "invalid port: " + portStr;
        return result;
      }
      parsedPort = parsedPort * 10 + (c - '0');
      if (parsedPort > 65535) {
        result.error = "port out of range: " + portStr;
        return result;
      }
    }
    if (parsedPort <= 0) {
      result.error = "port must be positive";
      return result;
    }
    result.port = static_cast<uint16_t>(parsedPort);
  }

  result.host = host;

  // Avoid duplicating /api/v1/ws if caller already included it.
  constexpr const char* kWsSuffix = "/api/v1/ws";
  std::string wsEndpoint;
  if (basePath.size() >= 10 &&
      basePath.compare(basePath.size() - 10, 10, kWsSuffix) == 0) {
    wsEndpoint = basePath;
  } else {
    wsEndpoint = basePath + kWsSuffix;
  }

  if (!token.empty()) {
    result.wsPath = wsEndpoint + "?token=" + urlEncode(token);
  } else {
    result.wsPath = wsEndpoint;
  }

  result.valid = true;
  return result;
}

std::string buildOtaDownloadUrl(const std::string& serverUrl, const std::string& otaUrl) {
  std::string target = trimWhitespace(otaUrl);
  if (target.empty()) {
    return "";
  }

  std::string lowerTarget = toLowerAscii(target);
  if (lowerTarget.compare(0, 7, "http://") == 0 ||
      lowerTarget.compare(0, 8, "https://") == 0) {
    return target;
  }

  const ParsedServerURL parsed = parseServerUrl(serverUrl, "");
  if (!parsed.valid) {
    return "";
  }

  std::string base = parsed.ssl ? "https://" : "http://";
  const bool isIpv6 = parsed.host.find(':') != std::string::npos;
  if (isIpv6) {
    base += "[" + parsed.host + "]";
  } else {
    base += parsed.host;
  }

  const bool defaultPort =
      (parsed.ssl && parsed.port == 443) || (!parsed.ssl && parsed.port == 80);
  if (!defaultPort) {
    base += ":" + std::to_string(parsed.port);
  }

  // Extract any basePath before /api/v1/ws from parsed.wsPath.
  std::string basePath;
  constexpr const char* kWsSuffix = "/api/v1/ws";
  const size_t suffixPos = parsed.wsPath.rfind(kWsSuffix);
  if (suffixPos != std::string::npos) {
    basePath = parsed.wsPath.substr(0, suffixPos);
  }
  while (!basePath.empty() && basePath.back() == '/') {
    basePath.pop_back();
  }

  if (target.front() != '/') {
    target.insert(target.begin(), '/');
  }

  return base + basePath + target;
}

std::string buildHelloFrame(
    const std::map<std::string, DeviceValue>& variables,
    const std::vector<std::string>& functions,
    const std::string& firmwareVersion,
    const std::map<std::string, DeviceValue>& info) {
  JsonDocument doc;
  doc["type"] = "device.hello";

  if (!firmwareVersion.empty()) {
    doc["firmware_version"] = firmwareVersion;
  }

  JsonObject varsObj = doc["variables"].to<JsonObject>();
  for (const auto& kv : variables) {
    writeDeviceValue(varsObj[kv.first], kv.second);
  }

  JsonArray funcsArr = doc["functions"].to<JsonArray>();
  for (const auto& fn : functions) {
    funcsArr.add(fn);
  }

  if (!info.empty()) {
    JsonObject infoObj = doc["info"].to<JsonObject>();
    for (const auto& kv : info) {
      writeDeviceValue(infoObj[kv.first], kv.second);
    }
  }

  std::string out;
  serializeJson(doc, out);
  return out;
}

std::string buildDeviceInfoFrame(const std::map<std::string, DeviceValue>& info) {
  JsonDocument doc;
  doc["type"] = "device.info";
  JsonObject infoObj = doc["info"].to<JsonObject>();
  for (const auto& kv : info) {
    writeDeviceValue(infoObj[kv.first], kv.second);
  }
  std::string out;
  serializeJson(doc, out);
  return out;
}

std::string buildSubscribeFrame(const std::string& prefix, const std::string& fleet) {
  JsonDocument doc;
  doc["type"] = "subscribe";
  doc["prefix"] = prefix;
  if (!fleet.empty()) {
    doc["fleet"] = fleet;
  }
  std::string out;
  serializeJson(doc, out);
  return out;
}

std::string buildUnsubscribeFrame(const std::string& prefix) {
  JsonDocument doc;
  doc["type"] = "unsubscribe";
  doc["prefix"] = prefix;
  std::string out;
  serializeJson(doc, out);
  return out;
}

std::string buildPublishFrame(
    const std::string& name,
    const std::string& data,
    const std::string& fleet,
    bool isPrivate) {
  JsonDocument doc;
  doc["type"] = "publish";
  doc["name"] = name;
  doc["data"] = data;
  if (!fleet.empty()) {
    doc["fleet"] = fleet;
  }
  if (isPrivate) {
    doc["private"] = true;
  }
  std::string out;
  serializeJson(doc, out);
  return out;
}

std::string buildVariableSetFrame(const std::string& key, const DeviceValue& value) {
  JsonDocument doc;
  doc["type"] = "variable.set";
  doc["key"] = key;
  writeDeviceValue(doc["value"], value);
  std::string out;
  serializeJson(doc, out);
  return out;
}

std::string buildFunctionResultFrame(
    const std::string& callId,
    int returnValue,
    const std::string& error) {
  JsonDocument doc;
  doc["type"] = "function.result";
  doc["call_id"] = callId;
  doc["return_value"] = returnValue;
  if (!error.empty()) {
    doc["error"] = error;
  }
  std::string out;
  serializeJson(doc, out);
  return out;
}

std::string buildOtaStatusFrame(
    int64_t deploymentId,
    const std::string& status,
    int progress,
    const std::string& error) {
  if (progress < 0) {
    progress = 0;
  } else if (progress > 100) {
    progress = 100;
  }

  JsonDocument doc;
  doc["type"] = "ota.status";
  doc["deployment_id"] = deploymentId;
  doc["status"] = status;
  doc["progress"] = progress;
  doc["error"] = error;
  std::string out;
  serializeJson(doc, out);
  return out;
}

std::string buildPingFrame() {
  return R"({"type":"ping"})";
}

bool parseTraceparent(const std::string& header, TraceParent& out) {
  out = TraceParent{};
  // version(2) - trace-id(32) - parent-id(16) - flags(2); future versions may append "-...".
  if (header.size() < 55 || header[2] != '-' || header[35] != '-' || header[52] != '-') {
    return false;
  }
  const std::string version = header.substr(0, 2);
  if (version == "ff" || (version == "00" && header.size() != 55) ||
      (header.size() > 55 && header[55] != '-')) {
    return false;
  }
  auto isLowerHex = [&header](size_t from, size_t len, bool& allZero) {
    allZero = true;
    for (size_t i = from; i < from + len; ++i) {
      const char c = header[i];
      if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'))) return false;
      if (c != '0') allZero = false;
    }
    return true;
  };
  bool zero = false;
  if (!isLowerHex(0, 2, zero) || !isLowerHex(53, 2, zero)) return false;
  if (!isLowerHex(3, 32, zero) || zero) return false;
  if (!isLowerHex(36, 16, zero) || zero) return false;

  out.traceId = header.substr(3, 32);
  out.parentId = header.substr(36, 16);
  out.flags = static_cast<uint8_t>(std::strtoul(header.substr(53, 2).c_str(), nullptr, 16));
  out.valid = true;
  return true;
}

bool parseIncomingFrame(const std::string& json, IncomingFrame& out) {
  out = IncomingFrame{};
  JsonDocument doc;
  DeserializationError err = deserializeJson(doc, json);
  if (err) {
    return false;
  }

  const char* typeStr = doc["type"] | "";
  std::string type(typeStr);

  if (type == "connected") {
    out.type = IncomingFrameType::Connected;
    out.clientId = doc["client_id"] | "";
    if (!doc["device_id"].isNull()) {
      out.hasDeviceId = true;
      out.deviceId = doc["device_id"].as<int64_t>();
    }
    return true;
  }

  if (type == "event") {
    out.type = IncomingFrameType::Event;
    JsonObject ev = doc["event"];
    if (!ev.isNull()) {
      out.event.id = ev["id"] | static_cast<int64_t>(0);
      out.event.name = ev["name"] | "";
      if (ev["data"].is<const char*>()) {
        out.event.data = ev["data"].as<const char*>();
      } else if (!ev["data"].isNull()) {
        std::string rawData;
        serializeJson(ev["data"], rawData);
        out.event.data = rawData;
      }
      if (!ev["source_device_id"].isNull()) {
        out.event.hasSourceDeviceId = true;
        out.event.sourceDeviceId = ev["source_device_id"].as<int64_t>();
      }
      out.event.sourceName = ev["source_name"] | "";
      out.event.fleet = ev["fleet"] | "";
      out.event.ttlSeconds = ev["ttl_seconds"] | 0;
      out.event.isPrivate = ev["private"] | false;
      out.event.publishedAt = ev["published_at"] | "";
    }
    return true;
  }

  if (type == "function.call") {
    out.type = IncomingFrameType::FunctionCall;
    out.functionCall.callId = doc["call_id"] | "";
    out.functionCall.name = doc["name"] | "";
    if (doc["arg"].is<const char*>()) {
      out.functionCall.arg = doc["arg"].as<const char*>();
    } else if (!doc["arg"].isNull()) {
      std::string rawArg;
      serializeJson(doc["arg"], rawArg);
      out.functionCall.arg = rawArg;
    }
    parseTraceparent(doc["traceparent"] | "", out.functionCall.traceparent);
    return true;
  }

  if (type == "presence") {
    out.type = IncomingFrameType::Presence;
    out.presence.deviceId = doc["device_id"] | static_cast<int64_t>(0);
    out.presence.uid = doc["uid"] | "";
    out.presence.online = doc["online"] | false;
    return true;
  }

  if (type == "pong") {
    out.type = IncomingFrameType::Pong;
    return true;
  }

  if (type == "error") {
    out.type = IncomingFrameType::Error;
    out.errorMessage = doc["message"] | "";
    return true;
  }

  if (type == "ota.update") {
    out.type = IncomingFrameType::OtaUpdate;
    out.otaUpdate.deploymentId = doc["deployment_id"] | static_cast<int64_t>(0);
    out.otaUpdate.version = doc["version"] | "";
    out.otaUpdate.url = doc["url"] | "";
    out.otaUpdate.sha256 = doc["sha256"] | "";
    out.otaUpdate.sizeBytes = doc["size_bytes"] | static_cast<int64_t>(0);
    parseTraceparent(doc["traceparent"] | "", out.otaUpdate.traceparent);
    return true;
  }

  if (type == "device.info.request") {
    out.type = IncomingFrameType::InfoRequest;
    return true;
  }

  out.type = IncomingFrameType::Unknown;
  return true;
}

bool matchEventPrefix(const std::string& prefix, const std::string& name) {
  if (prefix.empty() || prefix == "*") {
    return true;
  }
  return name.size() >= prefix.size() && name.compare(0, prefix.size(), prefix) == 0;
}

}  // namespace deviceos
