#include "AtomState.h"

#include <cmath>

namespace atom {

void StateBase::attach(ComponentHost& host) {
  if (host_) return;
  host_ = &host;
  for (const Follow& follow : follows_) listenTo(follow);
  if (writable_) registerCommand();
}

void StateBase::setWritable(bool on) {
  const bool wasWritable = writable_;
  writable_ = on;
  if (on && !wasWritable && host_) registerCommand();
}

void StateBase::setPublish(const char* event, const char* field) {
  publishEvent_ = event ? event : "";
  publishField_ = field ? field : "";
}

void StateBase::addFollow(const char* event, const char* field) {
  Follow follow{event ? event : "", field ? field : ""};
  follows_.push_back(follow);
  if (host_) listenTo(follow);
}

void StateBase::warn(const std::string& text) {
  if (host_) host_->warn(text);
}

void StateBase::listenTo(const Follow& follow) {
  const std::string field = follow.field;
  host_->listen(follow.event, [this, field](const DeviceEvent& event) {
    const uint32_t before = revision();
    std::string error;
    DeviceValue v;
    if (field.empty()) {
      if (!assignText(event.data, &error)) warn(event.name + " -> " + key() + ": " + error);
    } else if (!readJsonField(event.data, field, v)) {
      warn(event.name + ": no '" + field + "' field for " + key());
    } else if (!assign(v, &error)) {
      warn(event.name + " -> " + key() + ": " + error);
    }
    if (revision() != before) followedRevision_ = revision();
  });
}

void StateBase::registerCommand() {
  host_->command(key_, [this](const std::string& arg) -> FunctionResult {
    std::string error;
    if (!assignText(arg, &error)) return FunctionResult::fail(key() + ": " + error);
    const DeviceValue v = value();
    switch (v.type) {
      case ValueType::Bool:
        return v.boolVal ? 1 : 0;
      case ValueType::Int:
        return static_cast<int>(v.intVal);
      case ValueType::Double:
        return static_cast<int>(std::lround(v.doubleVal));
      default:
        return 1;
    }
  });
}

}  // namespace atom
