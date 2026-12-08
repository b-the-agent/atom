#include "DeviceOSTelemetry.h"

#include <ArduinoJson.h>

#include <cassert>
#include <cmath>
#include <cstring>
#include <iostream>
#include <set>
#include <string>
#include <vector>

using namespace deviceos;

namespace {

int testsPassed = 0;
uint32_t fakeNow = 0;
uint32_t fakeRandom = 0;

void pass(const char* name) {
  ++testsPassed;
  std::cout << "  [PASS] " << name << "\n";
}

Telemetry::Limits limits(size_t spans, size_t logs, size_t records) {
  Telemetry::Limits l;
  l.spans = spans;
  l.logs = logs;
  l.records = records;
  return l;
}

void beginFake(Telemetry& t, const Telemetry::Limits& l) {
  fakeNow = 1000;
  fakeRandom = 0x01020304;
  t.begin(l, []() { return fakeNow; }, []() { return fakeRandom++; });
}

bool isHex(const char* s, size_t len) {
  if (!s || std::strlen(s) != len) return false;
  for (size_t i = 0; i < len; ++i) {
    const char c = s[i];
    if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'))) return false;
  }
  return true;
}

// Drains every frame like the client does and returns them parsed.
std::vector<std::string> drain(Telemetry& t, uint32_t now, size_t maxBytes) {
  std::vector<std::string> frames;
  TelemetryFrame frame;
  while (t.nextFrame(now, maxBytes, frame)) {
    frames.push_back(frame.json);
    t.ack(frame);
    assert(frames.size() < 1000);
  }
  return frames;
}

void testRingDropsOldest() {
  TelemetryRing ring(3);
  for (int i = 0; i < 5; ++i) {
    ring.push(std::to_string(i));
  }
  assert(ring.size() == 3);
  assert(ring.dropped() == 2);
  assert(ring.at(0) == "2" && ring.at(1) == "3" && ring.at(2) == "4");
  ring.popFront(2);
  assert(ring.size() == 1 && ring.at(0) == "4");
  ring.push("5");
  ring.push("6");
  assert(ring.size() == 3 && ring.at(0) == "4" && ring.at(2) == "6");
  assert(ring.dropped() == 2);

  // Pop then refill before the storage ever filled up.
  TelemetryRing grow(4);
  grow.push("a");
  grow.push("b");
  grow.popFront(1);
  grow.push("c");
  grow.push("d");
  grow.push("e");
  assert(grow.size() == 4 && grow.dropped() == 0);
  assert(grow.at(0) == "b" && grow.at(3) == "e");

  TelemetryRing none(0);
  none.push("x");
  assert(none.size() == 0 && none.dropped() == 1);
  pass("testRingDropsOldest");
}

void testFrameFormat() {
  Telemetry t;
  beginFake(t, limits(8, 8, 8));

  {
    TelemetrySpan span = t.startSpan("cloud.connect");
    span.set("server.address", "atom.example").set("server.port", 443).set("tls", true);
    span.set("ratio", 1.5);
    fakeNow = 1450;
    span.ok();
  }
  t.log(LogLevel::Warn, "cloud disconnected");
  fakeNow = 1500;
  t.record("bno055").set("heading", 182.4f).set("pitch", 0.6f).set("count", 3).set("temp", NAN);

  TelemetryFrame frame;
  assert(t.nextFrame(2000, 6000, frame));
  assert(frame.spans == 1 && frame.logs == 1 && frame.records == 1);

  JsonDocument doc;
  assert(!deserializeJson(doc, frame.json));
  assert(std::string(doc["type"].as<const char*>()) == "telemetry");
  assert(doc["now"].as<uint32_t>() == 2000);
  assert(doc["dropped"].isNull());

  // A failed read (NaN) is left out rather than sent as null, which the server would read as 0.
  assert(doc["records"][0]["fields"].size() == 3);

  JsonObject span = doc["spans"][0];
  assert(isHex(span["trace_id"], 32));
  assert(isHex(span["span_id"], 16));
  assert(span["parent_id"].isNull());
  assert(std::string(span["name"].as<const char*>()) == "cloud.connect");
  assert(span["start"].as<uint32_t>() == 1000);
  assert(span["end"].as<uint32_t>() == 1450);
  assert(std::string(span["status"].as<const char*>()) == "ok");
  assert(span["message"].isNull());
  assert(std::string(span["attrs"]["server.address"].as<const char*>()) == "atom.example");
  assert(span["attrs"]["server.port"].as<int>() == 443);
  assert(span["attrs"]["tls"].as<bool>() == true);
  assert(span["attrs"]["ratio"].as<double>() == 1.5);

  JsonObject log = doc["logs"][0];
  assert(log["time"].as<uint32_t>() == 1450);
  assert(std::string(log["level"].as<const char*>()) == "warn");
  assert(std::string(log["body"].as<const char*>()) == "cloud disconnected");
  assert(log["trace_id"].isNull() && log["span_id"].isNull());

  JsonObject rec = doc["records"][0];
  assert(rec["time"].as<uint32_t>() == 1500);
  assert(std::string(rec["channel"].as<const char*>()) == "bno055");
  assert(frame.json.find("\"heading\":182.4") != std::string::npos);
  assert(rec["fields"]["pitch"].as<float>() == 0.6f);
  assert(frame.json.find("\"count\":3") != std::string::npos);

  // Nothing is removed until ack().
  TelemetryFrame again;
  assert(t.nextFrame(2000, 6000, again) && again.json == frame.json);
  t.ack(frame);
  assert(!t.nextFrame(2001, 6000, frame));

  // Empty sections are omitted.
  t.log(LogLevel::Info, "only a log");
  assert(t.nextFrame(3000, 6000, frame));
  assert(frame.json.find("\"spans\"") == std::string::npos);
  assert(frame.json.find("\"records\"") == std::string::npos);
  assert(frame.json.find("\"logs\":[") != std::string::npos);
  pass("testFrameFormat");
}

void testSpanStatusAndAlloyShapes() {
  Telemetry t;
  beginFake(t, limits(8, 8, 8));
  {
    TelemetrySpan span = t.startSpan("read_sensor");
    span.set("sensor", std::string("bno055"));
    span.fail("timeout");
  }
  {
    TelemetrySpan span = t.startSpan("unset_span");
    span.end();
    span.end();  // idempotent
    span.set("ignored", 1);
  }
  t.record("battery").set("value", 3.7f);
  t.record("empty");  // no fields: nothing committed

  std::vector<std::string> frames = drain(t, 5000, 6000);
  assert(frames.size() == 1);
  JsonDocument doc;
  assert(!deserializeJson(doc, frames[0]));
  assert(doc["spans"].size() == 2);
  assert(std::string(doc["spans"][0]["status"].as<const char*>()) == "error");
  assert(std::string(doc["spans"][0]["message"].as<const char*>()) == "timeout");
  assert(std::string(doc["spans"][0]["attrs"]["sensor"].as<const char*>()) == "bno055");
  assert(std::string(doc["spans"][1]["status"].as<const char*>()) == "unset");
  assert(doc["spans"][1]["attrs"].isNull());
  assert(doc["records"].size() == 1);
  assert(std::string(doc["records"][0]["channel"].as<const char*>()) == "battery");
  pass("testSpanStatusAndAlloyShapes");
}

void testSpanParenting() {
  Telemetry t;
  beginFake(t, limits(8, 8, 8));

  TraceParent remote;
  assert(parseTraceparent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", remote));
  {
    TelemetrySpan fn = t.startSpan("function rgb", &remote);
    t.log(LogLevel::Info, "inside function");
    {
      TelemetrySpan child = t.startSpan("read_sensor");
      t.log(LogLevel::Debug, "inside child");
      // Detached spans take the stack parent but never become one.
      TelemetrySpan detached = t.startSpan("wifi.connect", nullptr, true);
      t.log(LogLevel::Info, "still child");
    }
  }
  t.log(LogLevel::Info, "after");
  {
    TelemetrySpan root = t.startSpan("root");
  }

  std::vector<std::string> frames = drain(t, 9000, 6000);
  assert(frames.size() == 1);
  JsonDocument doc;
  assert(!deserializeJson(doc, frames[0]));
  // End order: wifi.connect, read_sensor, function rgb, root.
  JsonArray spans = doc["spans"];
  assert(spans.size() == 4);
  JsonObject detached = spans[0];
  JsonObject child = spans[1];
  JsonObject fn = spans[2];
  JsonObject root = spans[3];
  assert(std::string(fn["name"].as<const char*>()) == "function rgb");
  assert(std::string(fn["trace_id"].as<const char*>()) == "4bf92f3577b34da6a3ce929d0e0e4736");
  assert(std::string(fn["parent_id"].as<const char*>()) == "00f067aa0ba902b7");

  assert(std::string(child["trace_id"].as<const char*>()) == remote.traceId);
  assert(std::string(child["parent_id"].as<const char*>()) ==
         std::string(fn["span_id"].as<const char*>()));
  assert(std::string(detached["parent_id"].as<const char*>()) ==
         std::string(child["span_id"].as<const char*>()));

  assert(root["parent_id"].isNull());
  assert(std::string(root["trace_id"].as<const char*>()) != remote.traceId);

  JsonArray logs = doc["logs"];
  assert(logs.size() == 4);
  assert(std::string(logs[0]["span_id"].as<const char*>()) ==
         std::string(fn["span_id"].as<const char*>()));
  assert(std::string(logs[0]["trace_id"].as<const char*>()) == remote.traceId);
  assert(std::string(logs[1]["span_id"].as<const char*>()) ==
         std::string(child["span_id"].as<const char*>()));
  assert(std::string(logs[2]["span_id"].as<const char*>()) ==
         std::string(child["span_id"].as<const char*>()));
  assert(logs[3]["span_id"].isNull() && logs[3]["trace_id"].isNull());

  // Span ids are unique.
  std::set<std::string> ids;
  for (JsonObject s : spans) ids.insert(s["span_id"].as<const char*>());
  assert(ids.size() == 4);

  // An invalid traceparent falls back to normal parenting.
  TraceParent bad;
  { TelemetrySpan s = t.startSpan("fallback", &bad); }
  frames = drain(t, 9100, 6000);
  doc.clear();
  assert(!deserializeJson(doc, frames[0]));
  assert(doc["spans"][0]["parent_id"].isNull());
  pass("testSpanParenting");
}

void testDropCounting() {
  Telemetry t;
  Telemetry::Limits l = limits(2, 3, 4);
  l.openSpans = 2;
  beginFake(t, l);

  for (int i = 0; i < 5; ++i) {
    TelemetrySpan s = t.startSpan("s" + std::to_string(i));
  }
  for (int i = 0; i < 10; ++i) {
    t.log(LogLevel::Info, "log " + std::to_string(i));
  }
  for (int i = 0; i < 4; ++i) {
    t.record("sys").set("i", i);
  }
  {
    TelemetrySpan a = t.startSpan("a");
    TelemetrySpan b = t.startSpan("b");
    TelemetrySpan c = t.startSpan("c");  // over the open-span limit: inert, counted as dropped
    assert(!c.active());
    c.set("x", 1);
  }
  assert(t.spans().dropped() == 3 + 1 + 2);
  assert(t.logs().dropped() == 7);
  assert(t.records().dropped() == 0);

  std::vector<std::string> frames = drain(t, 10000, 6000);
  assert(frames.size() == 1);
  JsonDocument doc;
  assert(!deserializeJson(doc, frames[0]));
  assert(doc["dropped"]["spans"].as<int>() == 6);
  assert(doc["dropped"]["logs"].as<int>() == 7);
  assert(doc["dropped"]["records"].as<int>() == 0);
  assert(doc["spans"].size() == 2);
  assert(std::string(doc["spans"][1]["name"].as<const char*>()) == "a");
  assert(std::string(doc["logs"][0]["body"].as<const char*>()) == "log 7");
  assert(doc["records"].size() == 4);

  // Counters reset after a delivered frame; a drops-only frame is still sent.
  assert(t.spans().dropped() == 0 && t.logs().dropped() == 0);
  TelemetrySpan a = t.startSpan("a");
  TelemetrySpan b = t.startSpan("b");
  { TelemetrySpan c = t.startSpan("c"); }
  frames = drain(t, 10001, 6000);
  assert(frames.size() == 1);
  doc.clear();
  assert(!deserializeJson(doc, frames[0]));
  assert(doc["dropped"]["spans"].as<int>() == 1);
  assert(doc["spans"].isNull() && doc["logs"].isNull() && doc["records"].isNull());
  pass("testDropCounting");
}

void testChunking() {
  Telemetry t;
  beginFake(t, limits(64, 64, 61));
  for (int i = 0; i < 40; ++i) {
    TelemetrySpan s = t.startSpan("span " + std::to_string(i));
    s.set("payload", std::string(150, 'x'));
  }
  for (int i = 0; i < 64; ++i) {
    t.log(LogLevel::Info, "log " + std::to_string(i) + std::string(100, 'y'));
  }
  for (int i = 0; i < 64; ++i) {
    t.record("sys").set("i", i).set("heap_free", 40000 + i).set("rssi", -60);
  }
  const uint32_t droppedRecords = 3;
  assert(t.records().dropped() == droppedRecords);

  const size_t limit = 2048;
  std::vector<std::string> frames = drain(t, 20000, limit);
  assert(frames.size() > 3);

  std::vector<std::string> spanNames;
  std::vector<std::string> logBodies;
  std::vector<int> recordIds;
  int droppedSeen = 0;
  for (const std::string& f : frames) {
    assert(f.size() <= limit);
    JsonDocument doc;
    assert(!deserializeJson(doc, f));
    assert(std::string(doc["type"].as<const char*>()) == "telemetry");
    assert(doc["now"].as<uint32_t>() == 20000);
    for (JsonObject s : doc["spans"].as<JsonArray>()) spanNames.push_back(s["name"].as<const char*>());
    for (JsonObject l : doc["logs"].as<JsonArray>()) logBodies.push_back(l["body"].as<const char*>());
    for (JsonObject r : doc["records"].as<JsonArray>()) recordIds.push_back(r["fields"]["i"].as<int>());
    if (!doc["dropped"].isNull()) droppedSeen += doc["dropped"]["records"].as<int>();
    // Omitted rather than empty.
    assert(f.find("[]") == std::string::npos);
  }
  assert(spanNames.size() == 40 && logBodies.size() == 64 && recordIds.size() == 61);
  for (int i = 0; i < 40; ++i) assert(spanNames[i] == "span " + std::to_string(i));
  for (int i = 0; i < 64; ++i) assert(logBodies[i].rfind("log " + std::to_string(i), 0) == 0);
  for (int i = 0; i < 61; ++i) assert(recordIds[i] == i + 3);
  assert(droppedSeen == static_cast<int>(droppedRecords));

  // An item bigger than the limit is sent alone instead of being lost.
  t.log(LogLevel::Error, std::string(Telemetry::kMaxTextLen, 'z'));
  t.log(LogLevel::Info, "small");
  frames = drain(t, 20001, 64);
  assert(frames.size() == 2);
  JsonDocument doc;
  assert(!deserializeJson(doc, frames[0]));
  assert(doc["logs"].size() == 1);
  pass("testChunking");
}

void testLimitsAndDisabled() {
  Telemetry off;
  {
    TelemetrySpan s = off.startSpan("x");
    assert(!s.active());
  }
  off.log(LogLevel::Info, "nope");
  off.record("c").set("v", 1);
  TelemetryFrame frame;
  assert(!off.nextFrame(1, 6000, frame));

  Telemetry t;
  beginFake(t, limits(4, 4, 4));
  t.log(LogLevel::Info, std::string(1000, 'a'));
  assert(t.logs().at(0).size() < Telemetry::kMaxTextLen + 100);
  {
    TelemetryRecord r = t.record("many");
    for (int i = 0; i < 40; ++i) r.set(("f" + std::to_string(i)).c_str(), i);
  }
  JsonDocument doc;
  assert(!deserializeJson(doc, t.records().at(0)));
  assert(doc["fields"].size() == Telemetry::kMaxAttrs);
  pass("testLimitsAndDisabled");
}

}  // namespace

int main() {
  std::cout << "Running DeviceOS telemetry unit tests...\n";
  testRingDropsOldest();
  testFrameFormat();
  testSpanStatusAndAlloyShapes();
  testSpanParenting();
  testDropCounting();
  testChunking();
  testLimitsAndDisabled();
  std::cout << "All " << testsPassed << " test suites passed!\n";
  return 0;
}
