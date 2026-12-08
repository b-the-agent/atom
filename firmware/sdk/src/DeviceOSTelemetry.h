// DeviceOSTelemetry.h — platform-independent telemetry core: spans, logs and sensor records
// buffered in bounded RAM ring buffers and packed into "telemetry" WebSocket frames.
//
// The record call-site API (log("ch").set("a", x).set("b", y); committing at the end of the
// statement) and the RAM-buffered store-and-forward design are ported from AlloyLogger
// (https://github.com/alloyrobotics/alloy-logger-arduino), MIT License,
// Copyright (c) 2026 Hugh Phan.
//
// Uses only std types so it can be host-tested; the Arduino wiring (millis, random ids, heap,
// Wi-Fi stats) lives in DeviceOSClient.

#ifndef DEVICE_OS_TELEMETRY_H
#define DEVICE_OS_TELEMETRY_H

#include <cstddef>
#include <cstdint>
#include <functional>
#include <string>
#include <type_traits>
#include <utility>
#include <vector>

#include "DeviceOSProtocol.h"

namespace deviceos {

enum class LogLevel { Debug, Info, Warn, Error };
enum class SpanStatus { Unset, Ok, Error };

using TelemetryAttrs = std::vector<std::pair<std::string, DeviceValue>>;

// Bounded FIFO of serialized items. When full, push() drops the oldest item and counts it.
// Storage grows on demand up to the capacity, so an idle buffer costs almost nothing.
class TelemetryRing {
 public:
  explicit TelemetryRing(size_t capacity = 0) : cap_(capacity) {}

  void reset(size_t capacity);
  void push(std::string item);
  const std::string& at(size_t i) const { return buf_[(head_ + i) % cap_]; }
  void popFront(size_t n);
  size_t size() const { return count_; }
  size_t capacity() const { return cap_; }
  uint32_t dropped() const { return dropped_; }
  void addDropped(uint32_t n) { dropped_ += n; }
  void subtractDropped(uint32_t n) { dropped_ = n > dropped_ ? 0 : dropped_ - n; }

 private:
  std::vector<std::string> buf_;
  size_t cap_ = 0;
  size_t head_ = 0;
  size_t count_ = 0;
  uint32_t dropped_ = 0;
};

// One packed "telemetry" frame plus what it consumed, so the caller can ack() after sending.
struct TelemetryFrame {
  std::string json;
  size_t spans = 0;
  size_t logs = 0;
  size_t records = 0;
  uint32_t droppedSpans = 0;
  uint32_t droppedLogs = 0;
  uint32_t droppedRecords = 0;
};

class Telemetry;

// RAII span: ends at scope exit or on end(). Move-only; an inert span (telemetry disabled or too
// many open spans) accepts every call and does nothing.
class TelemetrySpan {
 public:
  TelemetrySpan() = default;
  TelemetrySpan(TelemetrySpan&& other) noexcept;
  TelemetrySpan& operator=(TelemetrySpan&& other) noexcept;
  TelemetrySpan(const TelemetrySpan&) = delete;
  TelemetrySpan& operator=(const TelemetrySpan&) = delete;
  ~TelemetrySpan() { end(); }

  TelemetrySpan& set(const char* key, const DeviceValue& value);
  // Accepts Arduino String and std::string values.
  template <typename S>
  auto set(const char* key, const S& value) -> decltype(value.c_str(), *this) {
    return set(key, DeviceValue(value.c_str()));
  }
  TelemetrySpan& ok();
  TelemetrySpan& fail(const std::string& message = "");
  template <typename S>
  auto fail(const S& message) -> decltype(message.c_str(), *this) {
    return fail(std::string(message.c_str()));
  }
  void end();
  bool active() const { return telemetry_ != nullptr; }

 private:
  friend class Telemetry;
  TelemetrySpan(Telemetry* telemetry, uint32_t handle) : telemetry_(telemetry), handle_(handle) {}

  Telemetry* telemetry_ = nullptr;
  uint32_t handle_ = 0;
};

// One sensor record. Built on the stack, committed to the buffer when the statement ends.
class TelemetryRecord {
 public:
  TelemetryRecord(TelemetryRecord&& other) noexcept;
  TelemetryRecord(const TelemetryRecord&) = delete;
  TelemetryRecord& operator=(const TelemetryRecord&) = delete;
  TelemetryRecord& operator=(TelemetryRecord&&) = delete;
  ~TelemetryRecord();

  template <typename T>
  TelemetryRecord& set(const char* name, T value) {
    static_assert(std::is_arithmetic<T>::value, "record fields must be numbers or bools");
    return setNumber(name, static_cast<double>(value), std::is_same<T, float>::value);
  }

 private:
  friend class Telemetry;
  struct Field {
    std::string name;
    double value;
    bool isFloat;
  };
  TelemetryRecord(Telemetry* telemetry, const char* channel);
  TelemetryRecord& setNumber(const char* name, double value, bool isFloat);

  Telemetry* telemetry_ = nullptr;
  uint32_t time_ = 0;
  std::string channel_;
  std::vector<Field> fields_;
};

class Telemetry {
 public:
  using Clock = std::function<uint32_t()>;
  using Random = std::function<uint32_t()>;

  struct Limits {
    size_t spans = 16;
    size_t logs = 16;
    size_t records = 24;
    size_t openSpans = 8;
  };

  // Item size caps keep every serialized item well under one frame.
  static constexpr size_t kMaxNameLen = 48;
  static constexpr size_t kMaxTextLen = 192;
  static constexpr size_t kMaxAttrs = 12;

  // Clears all buffers and enables collection. Before begin() every call is a no-op.
  void begin(const Limits& limits, Clock clock, Random random);
  bool enabled() const { return enabled_; }

  // A span parented by `parent` when valid, otherwise by the innermost open stacked span,
  // otherwise a new trace root. Detached spans are not pushed on the open-span stack, so
  // long-running SDK spans (wifi.connect) never adopt unrelated work as children.
  TelemetrySpan startSpan(
      const std::string& name,
      const TraceParent* parent = nullptr,
      bool detached = false);
  TelemetryRecord record(const char* channel) { return TelemetryRecord(this, channel); }
  // Logs carry the trace/span ids of the innermost open stacked span.
  void log(LogLevel level, const std::string& body, const TelemetryAttrs& attrs = {});

  // Packs as many buffered items as fit in maxBytes into one frame without removing them;
  // returns false when there is nothing to send. A single item larger than maxBytes is sent on
  // its own rather than lost. Call ack() after a successful send, before buffering anything else.
  bool nextFrame(uint32_t now, size_t maxBytes, TelemetryFrame& out) const;
  void ack(const TelemetryFrame& frame);

  const TelemetryRing& spans() const { return spans_; }
  const TelemetryRing& logs() const { return logs_; }
  const TelemetryRing& records() const { return records_; }

 private:
  friend class TelemetrySpan;
  friend class TelemetryRecord;

  struct OpenSpan {
    uint32_t handle = 0;
    uint8_t traceId[16] = {};
    uint8_t spanId[8] = {};
    uint8_t parentId[8] = {};
    bool hasParent = false;
    bool stacked = true;
    std::string name;
    uint32_t start = 0;
    SpanStatus status = SpanStatus::Unset;
    std::string message;
    TelemetryAttrs attrs;
  };

  OpenSpan* findOpen(uint32_t handle);
  void setSpanAttr(uint32_t handle, const char* key, const DeviceValue& value);
  void setSpanStatus(uint32_t handle, SpanStatus status, const std::string& message);
  void endSpan(uint32_t handle);
  void commitRecord(const TelemetryRecord& record);
  void fillRandom(uint8_t* out, size_t len);

  bool enabled_ = false;
  Limits limits_;
  Clock clock_;
  Random random_;
  uint32_t nextHandle_ = 1;
  std::vector<OpenSpan> open_;
  TelemetryRing spans_;
  TelemetryRing logs_;
  TelemetryRing records_;
};

}  // namespace deviceos

#endif  // DEVICE_OS_TELEMETRY_H
