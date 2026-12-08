// DeviceOSTelemetry.cpp — see DeviceOSTelemetry.h. The record API and RAM store-and-forward
// design are ported from AlloyLogger (https://github.com/alloyrobotics/alloy-logger-arduino),
// MIT License, Copyright (c) 2026 Hugh Phan.

#include "DeviceOSTelemetry.h"

#include <ArduinoJson.h>

#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>

namespace deviceos {

namespace {

// Cuts at a UTF-8 character boundary so truncation never produces invalid JSON text.
std::string truncated(const std::string& s, size_t maxLen) {
  if (s.size() <= maxLen) return s;
  size_t n = maxLen;
  while (n > 0 && (static_cast<unsigned char>(s[n]) & 0xC0) == 0x80) {
    --n;
  }
  return s.substr(0, n);
}

void toHex(const uint8_t* bytes, size_t len, char* out) {
  static const char kDigits[] = "0123456789abcdef";
  for (size_t i = 0; i < len; ++i) {
    out[i * 2] = kDigits[bytes[i] >> 4];
    out[i * 2 + 1] = kDigits[bytes[i] & 0x0F];
  }
  out[len * 2] = '\0';
}

bool fromHex(const std::string& hex, uint8_t* out, size_t len) {
  if (hex.size() != len * 2) return false;
  for (size_t i = 0; i < len * 2; ++i) {
    const char c = hex[i];
    uint8_t v;
    if (c >= '0' && c <= '9') {
      v = static_cast<uint8_t>(c - '0');
    } else if (c >= 'a' && c <= 'f') {
      v = static_cast<uint8_t>(c - 'a' + 10);
    } else {
      return false;
    }
    out[i / 2] = static_cast<uint8_t>((i % 2 == 0) ? (v << 4) : (out[i / 2] | v));
  }
  return true;
}

template <typename TProxy>
void writeValue(TProxy dst, const DeviceValue& value) {
  switch (value.type) {
    case ValueType::Null:
      dst = nullptr;
      break;
    case ValueType::Int:
      dst = value.intVal;
      break;
    case ValueType::Double:
      if (std::isfinite(value.doubleVal)) {
        dst = value.doubleVal;
      } else {
        dst = nullptr;
      }
      break;
    case ValueType::Bool:
      dst = value.boolVal;
      break;
    case ValueType::String:
      dst = truncated(value.stringVal, Telemetry::kMaxTextLen);
      break;
  }
}

void writeAttrs(JsonDocument& doc, const TelemetryAttrs& attrs) {
  if (attrs.empty()) return;
  JsonObject obj = doc["attrs"].to<JsonObject>();
  for (const auto& kv : attrs) {
    writeValue(obj[kv.first], kv.second);
  }
}

void upsertAttr(TelemetryAttrs& attrs, const char* key, const DeviceValue& value) {
  for (auto& kv : attrs) {
    if (kv.first == key) {
      kv.second = value;
      return;
    }
  }
  if (attrs.size() < Telemetry::kMaxAttrs) {
    attrs.emplace_back(truncated(key, Telemetry::kMaxNameLen), value);
  }
}

const char* levelName(LogLevel level) {
  switch (level) {
    case LogLevel::Debug:
      return "debug";
    case LogLevel::Info:
      return "info";
    case LogLevel::Warn:
      return "warn";
    case LogLevel::Error:
      return "error";
  }
  return "info";
}

const char* statusName(SpanStatus status) {
  switch (status) {
    case SpanStatus::Ok:
      return "ok";
    case SpanStatus::Error:
      return "error";
    case SpanStatus::Unset:
      break;
  }
  return "unset";
}

std::string serialize(const JsonDocument& doc) {
  std::string out;
  serializeJson(doc, out);
  return out;
}

}  // namespace

// ----------------------------- TelemetryRing ---------------------------------

void TelemetryRing::reset(size_t capacity) {
  std::vector<std::string>().swap(buf_);
  cap_ = capacity;
  head_ = 0;
  count_ = 0;
  dropped_ = 0;
}

void TelemetryRing::push(std::string item) {
  if (cap_ == 0) {
    ++dropped_;
    return;
  }
  if (count_ == cap_) {
    buf_[head_] = std::move(item);
    head_ = (head_ + 1) % cap_;
    ++dropped_;
    return;
  }
  const size_t idx = (head_ + count_) % cap_;
  if (idx == buf_.size()) {
    buf_.push_back(std::move(item));
  } else {
    buf_[idx] = std::move(item);
  }
  ++count_;
}

void TelemetryRing::popFront(size_t n) {
  n = std::min(n, count_);
  for (size_t i = 0; i < n; ++i) {
    std::string().swap(buf_[head_]);
    head_ = (head_ + 1) % cap_;
  }
  count_ -= n;
}

// ----------------------------- TelemetrySpan ---------------------------------

TelemetrySpan::TelemetrySpan(TelemetrySpan&& other) noexcept
    : telemetry_(other.telemetry_), handle_(other.handle_) {
  other.telemetry_ = nullptr;
  other.handle_ = 0;
}

TelemetrySpan& TelemetrySpan::operator=(TelemetrySpan&& other) noexcept {
  if (this != &other) {
    end();
    telemetry_ = other.telemetry_;
    handle_ = other.handle_;
    other.telemetry_ = nullptr;
    other.handle_ = 0;
  }
  return *this;
}

TelemetrySpan& TelemetrySpan::set(const char* key, const DeviceValue& value) {
  if (telemetry_ && key) telemetry_->setSpanAttr(handle_, key, value);
  return *this;
}

TelemetrySpan& TelemetrySpan::ok() {
  if (telemetry_) telemetry_->setSpanStatus(handle_, SpanStatus::Ok, "");
  return *this;
}

TelemetrySpan& TelemetrySpan::fail(const std::string& message) {
  if (telemetry_) telemetry_->setSpanStatus(handle_, SpanStatus::Error, message);
  return *this;
}

void TelemetrySpan::end() {
  if (!telemetry_) return;
  telemetry_->endSpan(handle_);
  telemetry_ = nullptr;
  handle_ = 0;
}

// ----------------------------- TelemetryRecord -------------------------------

TelemetryRecord::TelemetryRecord(Telemetry* telemetry, const char* channel) {
  if (!telemetry || !telemetry->enabled_ || !channel || !*channel) return;
  telemetry_ = telemetry;
  time_ = telemetry->clock_();
  channel_ = truncated(channel, Telemetry::kMaxNameLen);
}

TelemetryRecord::TelemetryRecord(TelemetryRecord&& other) noexcept
    : telemetry_(other.telemetry_),
      time_(other.time_),
      channel_(std::move(other.channel_)),
      fields_(std::move(other.fields_)) {
  other.telemetry_ = nullptr;
}

TelemetryRecord::~TelemetryRecord() {
  if (telemetry_ && !fields_.empty()) telemetry_->commitRecord(*this);
}

TelemetryRecord& TelemetryRecord::setNumber(const char* name, double value, bool isFloat) {
  if (!telemetry_ || !name || !*name) return *this;
  for (auto& f : fields_) {
    if (f.name == name) {
      f.value = value;
      f.isFloat = isFloat;
      return *this;
    }
  }
  if (fields_.size() < Telemetry::kMaxAttrs) {
    fields_.push_back(Field{truncated(name, Telemetry::kMaxNameLen), value, isFloat});
  }
  return *this;
}

// ----------------------------- Telemetry -------------------------------------

void Telemetry::begin(const Limits& limits, Clock clock, Random random) {
  limits_ = limits;
  clock_ = std::move(clock);
  random_ = std::move(random);
  open_.clear();
  open_.reserve(limits_.openSpans);
  spans_.reset(limits_.spans);
  logs_.reset(limits_.logs);
  records_.reset(limits_.records);
  enabled_ = clock_ && random_;
}

void Telemetry::fillRandom(uint8_t* out, size_t len) {
  bool allZero = true;
  while (allZero) {
    for (size_t i = 0; i < len; i += 4) {
      const uint32_t r = random_();
      for (size_t b = 0; b < 4 && i + b < len; ++b) {
        out[i + b] = static_cast<uint8_t>(r >> (8 * b));
        if (out[i + b] != 0) allZero = false;
      }
    }
  }
}

TelemetrySpan Telemetry::startSpan(
    const std::string& name,
    const TraceParent* parent,
    bool detached) {
  if (!enabled_) return TelemetrySpan();
  if (open_.size() >= limits_.openSpans) {
    spans_.addDropped(1);
    return TelemetrySpan();
  }

  OpenSpan span;
  span.handle = nextHandle_++;
  if (nextHandle_ == 0) nextHandle_ = 1;
  span.stacked = !detached;
  span.name = truncated(name, kMaxNameLen);
  span.start = clock_();

  const OpenSpan* stackTop = nullptr;
  for (auto it = open_.rbegin(); it != open_.rend(); ++it) {
    if (it->stacked) {
      stackTop = &*it;
      break;
    }
  }

  if (parent && parent->valid && fromHex(parent->traceId, span.traceId, 16) &&
      fromHex(parent->parentId, span.parentId, 8)) {
    span.hasParent = true;
  } else if (stackTop) {
    std::copy(stackTop->traceId, stackTop->traceId + 16, span.traceId);
    std::copy(stackTop->spanId, stackTop->spanId + 8, span.parentId);
    span.hasParent = true;
  } else {
    fillRandom(span.traceId, 16);
  }
  fillRandom(span.spanId, 8);

  const uint32_t handle = span.handle;
  open_.push_back(std::move(span));
  return TelemetrySpan(this, handle);
}

Telemetry::OpenSpan* Telemetry::findOpen(uint32_t handle) {
  for (auto& s : open_) {
    if (s.handle == handle) return &s;
  }
  return nullptr;
}

void Telemetry::setSpanAttr(uint32_t handle, const char* key, const DeviceValue& value) {
  OpenSpan* s = findOpen(handle);
  if (s) upsertAttr(s->attrs, key, value);
}

void Telemetry::setSpanStatus(uint32_t handle, SpanStatus status, const std::string& message) {
  OpenSpan* s = findOpen(handle);
  if (!s) return;
  s->status = status;
  s->message = truncated(message, kMaxTextLen);
}

void Telemetry::endSpan(uint32_t handle) {
  auto it = std::find_if(open_.begin(), open_.end(), [handle](const OpenSpan& s) {
    return s.handle == handle;
  });
  if (it == open_.end()) return;

  char trace[33];
  char id[17];
  JsonDocument doc;
  toHex(it->traceId, 16, trace);
  doc["trace_id"] = trace;
  toHex(it->spanId, 8, id);
  doc["span_id"] = id;
  if (it->hasParent) {
    toHex(it->parentId, 8, id);
    doc["parent_id"] = id;
  }
  doc["name"] = it->name;
  doc["start"] = it->start;
  doc["end"] = clock_();
  doc["status"] = statusName(it->status);
  if (!it->message.empty()) doc["message"] = it->message;
  writeAttrs(doc, it->attrs);

  open_.erase(it);
  spans_.push(serialize(doc));
}

void Telemetry::log(LogLevel level, const std::string& body, const TelemetryAttrs& attrs) {
  if (!enabled_) return;
  JsonDocument doc;
  doc["time"] = clock_();
  doc["level"] = levelName(level);
  doc["body"] = truncated(body, kMaxTextLen);
  for (auto it = open_.rbegin(); it != open_.rend(); ++it) {
    if (!it->stacked) continue;
    char trace[33];
    char id[17];
    toHex(it->traceId, 16, trace);
    toHex(it->spanId, 8, id);
    doc["trace_id"] = trace;
    doc["span_id"] = id;
    break;
  }
  if (attrs.size() > kMaxAttrs) {
    writeAttrs(doc, TelemetryAttrs(attrs.begin(), attrs.begin() + kMaxAttrs));
  } else {
    writeAttrs(doc, attrs);
  }
  logs_.push(serialize(doc));
}

void Telemetry::commitRecord(const TelemetryRecord& record) {
  JsonDocument doc;
  doc["time"] = record.time_;
  doc["channel"] = record.channel_;
  JsonObject fields = doc["fields"].to<JsonObject>();
  for (const auto& f : record.fields_) {
    if (!std::isfinite(f.value)) {
      continue;  // a failed read is a gap, not a value
    } else if (f.isFloat) {
      fields[f.name] = static_cast<float>(f.value);
    } else if (f.value == std::floor(f.value) && std::fabs(f.value) < 9.0e15) {
      fields[f.name] = static_cast<int64_t>(f.value);
    } else {
      fields[f.name] = f.value;
    }
  }
  records_.push(serialize(doc));
}

bool Telemetry::nextFrame(uint32_t now, size_t maxBytes, TelemetryFrame& out) const {
  out = TelemetryFrame{};
  out.droppedSpans = spans_.dropped();
  out.droppedLogs = logs_.dropped();
  out.droppedRecords = records_.dropped();
  const bool anyDropped = out.droppedSpans || out.droppedLogs || out.droppedRecords;
  if (!anyDropped && spans_.size() == 0 && logs_.size() == 0 && records_.size() == 0) {
    return false;
  }

  char buf[112];
  std::snprintf(buf, sizeof(buf), "{\"type\":\"telemetry\",\"now\":%lu",
                static_cast<unsigned long>(now));
  std::string head(buf);
  std::string tail;
  if (anyDropped) {
    std::snprintf(buf, sizeof(buf), ",\"dropped\":{\"spans\":%lu,\"logs\":%lu,\"records\":%lu}",
                  static_cast<unsigned long>(out.droppedSpans),
                  static_cast<unsigned long>(out.droppedLogs),
                  static_cast<unsigned long>(out.droppedRecords));
    tail = buf;
  }
  tail += "}";

  struct Section {
    const char* key;
    const TelemetryRing* ring;
    size_t* taken;
  };
  const Section sections[] = {
      {"spans", &spans_, &out.spans},
      {"logs", &logs_, &out.logs},
      {"records", &records_, &out.records},
  };

  // Items are appended straight into the frame so a flush holds one copy of it, which
  // matters on ESP8266 right after a reconnect, when the buffers are fullest.
  out.json.reserve(std::min(maxBytes, static_cast<size_t>(16384)) + tail.size());
  out.json = head;
  size_t used = head.size() + tail.size();
  bool full = false;
  for (const Section& section : sections) {
    if (full || section.ring->size() == 0) continue;
    // Opening ,"key":[ and closing ] are charged to the section's first item.
    const size_t open = 6 + std::strlen(section.key);
    for (size_t i = 0; i < section.ring->size(); ++i) {
      const std::string& item = section.ring->at(i);
      const size_t cost = item.size() + (*section.taken == 0 ? open : 1);
      const bool frameEmpty = out.spans + out.logs + out.records == 0;
      if (used + cost > maxBytes && !frameEmpty) {
        full = true;
        break;
      }
      if (*section.taken == 0) {
        out.json += ",\"";
        out.json += section.key;
        out.json += "\":[";
      } else {
        out.json += ',';
      }
      out.json += item;
      used += cost;
      ++*section.taken;
    }
    if (*section.taken > 0) out.json += ']';
  }
  out.json += tail;
  return true;
}

void Telemetry::ack(const TelemetryFrame& frame) {
  spans_.popFront(frame.spans);
  logs_.popFront(frame.logs);
  records_.popFront(frame.records);
  spans_.subtractDropped(frame.droppedSpans);
  logs_.subtractDropped(frame.droppedLogs);
  records_.subtractDropped(frame.droppedRecords);
}

}  // namespace deviceos
