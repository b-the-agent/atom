#ifndef DEVICE_OS_PROTOCOL_H
#define DEVICE_OS_PROTOCOL_H

#include <cstdint>
#include <map>
#include <string>
#include <vector>

namespace deviceos {

enum class ValueType {
  Null,
  Int,
  Double,
  Bool,
  String
};

struct DeviceValue {
  ValueType type = ValueType::Null;
  int64_t intVal = 0;
  double doubleVal = 0.0;
  bool boolVal = false;
  std::string stringVal;

  DeviceValue() = default;
  DeviceValue(int v) : type(ValueType::Int), intVal(static_cast<int64_t>(v)) {}
  DeviceValue(long v) : type(ValueType::Int), intVal(static_cast<int64_t>(v)) {}
  // long long (not int64_t) so the overload set also compiles on LP64 hosts, where int64_t is long.
  DeviceValue(long long v) : type(ValueType::Int), intVal(static_cast<int64_t>(v)) {}
  DeviceValue(uint32_t v) : type(ValueType::Int), intVal(static_cast<int64_t>(v)) {}
  DeviceValue(float v) : type(ValueType::Double), doubleVal(static_cast<double>(v)) {}
  DeviceValue(double v) : type(ValueType::Double), doubleVal(v) {}
  DeviceValue(bool v) : type(ValueType::Bool), boolVal(v) {}
  DeviceValue(const char* v) : type(ValueType::String), stringVal(v ? v : "") {}
  DeviceValue(std::string v) : type(ValueType::String), stringVal(std::move(v)) {}

  bool operator==(const DeviceValue& other) const;
  bool operator!=(const DeviceValue& other) const { return !(*this == other); }
};

struct ParsedServerURL {
  bool valid = false;
  std::string host;
  uint16_t port = 80;
  bool ssl = false;
  std::string wsPath;
  std::string error;
};

enum class IncomingFrameType {
  Unknown,
  Connected,
  Event,
  FunctionCall,
  Presence,
  Pong,
  Error,
  OtaUpdate,
  InfoRequest
};

// W3C trace context carried by server frames: "00-<32 hex trace>-<16 hex span>-<2 hex flags>".
struct TraceParent {
  bool valid = false;
  std::string traceId;   // 32 lowercase hex chars
  std::string parentId;  // 16 lowercase hex chars
  uint8_t flags = 0;
};

struct OtaUpdate {
  int64_t deploymentId = 0;
  std::string version;
  std::string url;
  std::string sha256;
  int64_t sizeBytes = 0;
  TraceParent traceparent;
};

struct DeviceEvent {
  int64_t id = 0;
  std::string name;
  std::string data;
  bool hasSourceDeviceId = false;
  int64_t sourceDeviceId = 0;
  std::string sourceName;
  std::string fleet;
  int ttlSeconds = 0;
  bool isPrivate = false;
  std::string publishedAt;
};

struct FunctionCallFrame {
  std::string callId;
  std::string name;
  std::string arg;
  TraceParent traceparent;
};

struct PresenceFrame {
  int64_t deviceId = 0;
  std::string uid;
  bool online = false;
};

struct IncomingFrame {
  IncomingFrameType type = IncomingFrameType::Unknown;
  std::string clientId;
  bool hasDeviceId = false;
  int64_t deviceId = 0;
  DeviceEvent event;
  FunctionCallFrame functionCall;
  PresenceFrame presence;
  OtaUpdate otaUpdate;
  std::string errorMessage;
};

// Parses http(s):// or ws(s):// URLs into host, port, ssl, and /api/v1/ws?token=...
ParsedServerURL parseServerUrl(const std::string& serverUrl, const std::string& token);

// Resolves an OTA binary URL (relative path or absolute URL) against the configured server URL.
std::string buildOtaDownloadUrl(const std::string& serverUrl, const std::string& otaUrl);

// Outgoing frame builders matching Go handlers/ws/ws.go wire protocol.
// info is what the console shows under Device info, such as chip, ip, and reset_reason.
std::string buildHelloFrame(
    const std::map<std::string, DeviceValue>& variables,
    const std::vector<std::string>& functions,
    const std::string& firmwareVersion,
    const std::map<std::string, DeviceValue>& info = {});

// Answers a device.info.request with what the console shows under Device info.
std::string buildDeviceInfoFrame(const std::map<std::string, DeviceValue>& info);

std::string buildSubscribeFrame(const std::string& prefix, const std::string& fleet = "");
std::string buildUnsubscribeFrame(const std::string& prefix);
std::string buildPublishFrame(
    const std::string& name,
    const std::string& data,
    const std::string& fleet = "",
    bool isPrivate = false);
std::string buildVariableSetFrame(const std::string& key, const DeviceValue& value);
std::string buildFunctionResultFrame(
    const std::string& callId,
    int returnValue,
    const std::string& error = "");
std::string buildOtaStatusFrame(
    int64_t deploymentId,
    const std::string& status,
    int progress,
    const std::string& error = "");
std::string buildPingFrame();

// Parses a W3C traceparent header. Returns false (and out.valid = false) when malformed.
bool parseTraceparent(const std::string& header, TraceParent& out);

// Incoming frame parser matching Go handlers/ws/ws.go wire protocol.
bool parseIncomingFrame(const std::string& json, IncomingFrame& out);

// Prefix matcher mirroring Go eventbus.MatchPrefix.
bool matchEventPrefix(const std::string& prefix, const std::string& name);

}  // namespace deviceos

#endif  // DEVICE_OS_PROTOCOL_H
