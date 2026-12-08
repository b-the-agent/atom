#ifndef ATOM_PROTOCOL_H
#define ATOM_PROTOCOL_H

#include <cstdint>
#include <map>
#include <string>
#include <vector>

namespace atom {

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
  InfoRequest,
  VariableGet,
  DeviceSignal,
  DeviceCommand,
  Time,
  LedgerSync,
  LedgerAck,
  PublishAck,
  OtaApply
};

// Particle's particle::ContentType, with the CoAP content-format numbers as values.
enum class ContentType : uint16_t {
  TEXT = 0,
  JPEG = 22,
  PNG = 23,
  BINARY = 42,
  JSON = 50
};

// Limits from the `connected` frame (docs/protocol.md "Limits"); defaults match the server.
struct ServerLimits {
  int maxEventName = 64;
  int maxEventData = 16384;
  int maxVariableName = 64;
  int maxVariableValue = 1024;
  int maxFunctionName = 64;
  int maxFunctionArg = 1024;
  int maxLedgerData = 16384;
  int publishBurst = 4;
  int publishPerSecond = 1;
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
  bool force = false;
  TraceParent traceparent;
};

// Server -> device "ota.apply": install the staged update with this deployment id now.
struct OtaApplyFrame {
  int64_t deploymentId = 0;
};

struct DeviceEvent {
  int64_t id = 0;
  std::string name;
  std::string data;         // as sent; base64 for binary content types
  std::string contentType;  // MIME type, "text/plain" when the server omits it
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

// variable.get (requestId, key), device.command (requestId = command_id, key = command)
// and time (requestId, unixMs).
struct RequestFrame {
  std::string requestId;
  std::string key;
  int64_t unixMs = 0;
};

struct LedgerSyncFrame {
  std::string name;
  std::string scope;
  std::string data;  // JSON object text
  std::string updatedAt;
};

// publish.ack (id = ack_id, eventId) and ledger.ack (id = request_id, name).
struct AckFrame {
  std::string id;
  std::string name;
  bool ok = false;
  std::string error;
  std::string eventId;
};

struct IncomingFrame {
  IncomingFrameType type = IncomingFrameType::Unknown;
  std::string clientId;
  bool hasDeviceId = false;
  int64_t deviceId = 0;
  int64_t serverTimeMs = 0;
  int keepaliveS = 0;
  bool hasLimits = false;
  ServerLimits limits;
  DeviceEvent event;
  FunctionCallFrame functionCall;
  PresenceFrame presence;
  OtaUpdate otaUpdate;
  OtaApplyFrame otaApply;
  RequestFrame request;
  LedgerSyncFrame ledger;
  AckFrame ack;
  bool signal = false;
  std::string errorMessage;
};

struct HelloFrame {
  std::string firmwareVersion;
  std::map<std::string, DeviceValue> variables;
  std::vector<std::string> functions;
  // info: what the console shows under Device info (chip, ip, ...); system: Particle-style
  // describe fields. The server merges both into the device's info.
  std::map<std::string, DeviceValue> info;
  std::map<std::string, DeviceValue> system;
  std::string resetReason;  // empty: omitted (only the first hello after boot carries it)
  uint32_t resetReasonData = 0;
  bool safeMode = false;
};

// Optional power source and battery, filled by an application callback.
struct PowerVitals {
  std::string source;  // e.g. "usb_host", "battery"
  bool hasBattery = false;
  double batteryCharge = 0.0;  // percent
  std::string batteryState;    // e.g. "charging", "charged", "discharging"
};

// Snapshot for `device.vitals`. Negative numbers and empty strings are omitted.
struct DeviceVitals {
  int64_t uptime = -1;
  int64_t memoryTotal = -1;
  int64_t memoryUsed = -1;
  int64_t memoryFree = -1;
  std::string resetReason;
  int64_t loopMaxMs = -1;

  bool hasSignal = false;
  int rssi = 0;
  int signalStrength = 0;
  int signalQuality = 0;
  std::string networkStatus;
  int64_t networkAttempts = -1;
  int64_t networkDisconnects = -1;
  std::string ip;
  std::string gateway;
  std::string ssid;

  std::string cloudStatus;
  int64_t cloudAttempts = -1;
  int64_t cloudDisconnects = -1;
  int64_t roundTripMs = -1;
  int64_t publishesSent = -1;
  int64_t publishesRateLimited = -1;

  PowerVitals power;
};

struct PublishFrame {
  std::string name;
  std::string data;  // raw bytes; base64-encoded on the wire for binary content types
  ContentType contentType = ContentType::TEXT;
  int ttl = 0;  // seconds; 0 lets the server pick its default
  std::string fleet;
  bool isPrivate = false;
  std::string ackId;
};

// Particle's publish rate limit: `burst` events at once, refilled at `perSecond`.
class TokenBucket {
 public:
  void reset(int burst, int perSecond, uint32_t nowMs);
  bool take(uint32_t nowMs);

 private:
  int64_t capacityMilli_ = 4000;
  int64_t tokensMilli_ = 4000;
  int64_t refillPerSecond_ = 1;
  uint32_t lastMs_ = 0;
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
// status is deferred | downloading | flashing | staged | rebooting | failed. "staged" means
// downloaded and verified, waiting to install, with the reason in error ("waiting for idle"); a
// fallback to the previous firmware is "failed" with an error starting "rolled back: ".
std::string buildOtaStatusFrame(
    int64_t deploymentId,
    const std::string& status,
    int progress,
    const std::string& error = "");
std::string buildPingFrame();

std::string buildHelloFrame(const HelloFrame& hello);
std::string buildKeepaliveFrame(int seconds);
std::string buildVitalsFrame(const DeviceVitals& vitals);
// reason: sleep | reset | ota | user | safe_mode. sleep_seconds is sent only when > 0.
std::string buildGoodbyeFrame(const std::string& reason, uint32_t sleepSeconds = 0);
std::string buildPublishFrame(const PublishFrame& publish);
// Omits `value` when error is set.
// device.command.result: status is done, deferred, failed or unsupported.
std::string buildCommandResultFrame(
    const std::string& commandId,
    const std::string& command,
    const std::string& status,
    const std::string& error = "");
std::string buildVariableValueFrame(
    const std::string& requestId,
    const std::string& key,
    const DeviceValue& value,
    const std::string& error = "");
std::string buildTimeSyncFrame(const std::string& requestId);
std::string buildLedgerGetFrame(const std::string& name);
// dataJson must be a JSON object; returns "" otherwise. setMode: replace | merge.
std::string buildLedgerSetFrame(
    const std::string& name,
    const std::string& dataJson,
    const std::string& setMode,
    const std::string& requestId = "");

const char* contentTypeMime(ContentType type);
ContentType contentTypeFromMime(const std::string& mime);
// Binary content types travel as base64 in `data`.
bool contentTypeIsBinary(ContentType type);
// Size of `data` on the wire (base64 length for binary types), as the server counts it.
size_t publishDataSize(size_t rawSize, ContentType type);
// "bool", "int", "double", "string", or "" for Null.
const char* variableTypeName(ValueType type);
// Bytes `value` takes when serialized as JSON.
size_t jsonValueSize(const DeviceValue& value);

std::string base64Encode(const uint8_t* data, size_t size);
// Returns false on malformed input.
bool base64Decode(const std::string& in, std::string& out);

// Shallow-merges the top-level keys of patch into base; both must be JSON objects.
// Returns "" if either is not an object.
std::string mergeJsonObjects(const std::string& base, const std::string& patch);
// True if json is a JSON object; returns its compact serialized length in size.
bool jsonObjectSize(const std::string& json, size_t& size);

// Particle-style Wi-Fi signal percentages. Strength maps -100..-50 dBm to 0..100; quality is an
// SNR estimate against a nominal -94 dBm noise floor (ESP chips do not report noise).
int wifiSignalStrength(int rssi);
int wifiSignalQuality(int rssi);

// Parses a W3C traceparent header. Returns false (and out.valid = false) when malformed.
bool parseTraceparent(const std::string& header, TraceParent& out);

// Incoming frame parser matching Go handlers/ws/ws.go wire protocol.
bool parseIncomingFrame(const std::string& json, IncomingFrame& out);

// Prefix matcher mirroring Go eventbus.MatchPrefix.
bool matchEventPrefix(const std::string& prefix, const std::string& name);

}  // namespace atom

#endif  // ATOM_PROTOCOL_H
