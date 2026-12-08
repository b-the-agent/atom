// AtomJson.h — the SDK's only calls into ArduinoJson's parser and string serializer.
//
// ArduinoJson is header-only, so every source file that parses or serializes gets its own copy of
// that code (about 1.5 KB each). The SDK's files call these instead; they live in
// AtomProtocol.cpp.

#ifndef ATOM_JSON_H
#define ATOM_JSON_H

#include <ArduinoJson.h>

#include <string>

namespace atom {

// Parses NUL-terminated text, the reader sketches use most (`deserializeJson(doc, s.c_str())`).
DeserializationError parseJson(JsonDocument& doc, const char* json);
std::string toJson(JsonVariantConst value);

}  // namespace atom

#endif  // ATOM_JSON_H
