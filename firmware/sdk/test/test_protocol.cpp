#include "DeviceOSProtocol.h"

#include <ArduinoJson.h>

#include <cassert>
#include <cmath>
#include <iostream>
#include <map>
#include <string>
#include <vector>

using namespace deviceos;

namespace {

int testsPassed = 0;

void pass(const char* name) {
  ++testsPassed;
  std::cout << "  [PASS] " << name << "\n";
}

void testParseServerUrl() {
  {
    auto p = parseServerUrl("http://192.168.1.10:8000", "dos_abc123");
    assert(p.valid);
    assert(p.host == "192.168.1.10");
    assert(p.port == 8000);
    assert(!p.ssl);
    assert(p.wsPath == "/api/v1/ws?token=dos_abc123");
  }
  {
    auto p = parseServerUrl("https://cloud.deviceos.io", "tok+1/2");
    assert(p.valid);
    assert(p.host == "cloud.deviceos.io");
    assert(p.port == 443);
    assert(p.ssl);
    assert(p.wsPath == "/api/v1/ws?token=tok%2B1%2F2");
  }
  {
    auto p = parseServerUrl("https://example.com:8443/iot/", "my_token");
    assert(p.valid);
    assert(p.host == "example.com");
    assert(p.port == 8443);
    assert(p.ssl);
    assert(p.wsPath == "/iot/api/v1/ws?token=my_token");
  }
  {
    auto p = parseServerUrl("ws://localhost:9000/api/v1/ws", "t1");
    assert(p.valid);
    assert(p.host == "localhost");
    assert(p.port == 9000);
    assert(!p.ssl);
    assert(p.wsPath == "/api/v1/ws?token=t1");
  }
  {
    auto p = parseServerUrl("", "tok");
    assert(!p.valid);
  }
  {
    auto p = parseServerUrl("ftp://invalid.example", "tok");
    assert(!p.valid);
  }
  {
    auto p = parseServerUrl("http://192.168.1.1:99999", "tok");
    assert(!p.valid);
  }
  pass("testParseServerUrl");
}

void testBuildHelloFrame() {
  std::map<std::string, DeviceValue> vars;
  vars["light"] = DeviceValue(420);
  vars["temp"] = DeviceValue(23.5);
  vars["active"] = DeviceValue(true);
  vars["led_state"] = DeviceValue("cyan");

  std::vector<std::string> funcs = {"rgb", "blink", "reboot"};
  std::string json = buildHelloFrame(vars, funcs, "1.0.0-cyd");

  JsonDocument doc;
  assert(!deserializeJson(doc, json));
  assert(std::string(doc["type"].as<const char*>()) == "device.hello");
  assert(std::string(doc["firmware_version"].as<const char*>()) == "1.0.0-cyd");
  assert(doc["variables"]["light"].as<int>() == 420);
  assert(std::fabs(doc["variables"]["temp"].as<double>() - 23.5) < 1e-6);
  assert(doc["variables"]["active"].as<bool>() == true);
  assert(std::string(doc["variables"]["led_state"].as<const char*>()) == "cyan");
  assert(doc["functions"].size() == 3);
  assert(std::string(doc["functions"][0].as<const char*>()) == "rgb");
  assert(std::string(doc["functions"][1].as<const char*>()) == "blink");
  assert(std::string(doc["functions"][2].as<const char*>()) == "reboot");
  assert(doc["info"].isNull());

  std::map<std::string, DeviceValue> info;
  info["chip"] = DeviceValue("ESP32-S3");
  info["flash_bytes"] = DeviceValue(static_cast<uint32_t>(8388608));
  JsonDocument withInfo;
  assert(!deserializeJson(withInfo, buildHelloFrame(vars, funcs, "1.0.0-cyd", info)));
  assert(std::string(withInfo["info"]["chip"].as<const char*>()) == "ESP32-S3");
  assert(withInfo["info"]["flash_bytes"].as<long long>() == 8388608);
  JsonDocument reply;
  assert(!deserializeJson(reply, buildDeviceInfoFrame(info)));
  assert(std::string(reply["type"].as<const char*>()) == "device.info");
  assert(std::string(reply["info"]["chip"].as<const char*>()) == "ESP32-S3");
  pass("testBuildHelloFrame");
}

void testBuildPublishAndSubscribeFrames() {
  {
    std::string json = buildPublishFrame("cyd/button", "short_press", "lab", true);
    JsonDocument doc;
    assert(!deserializeJson(doc, json));
    assert(std::string(doc["type"].as<const char*>()) == "publish");
    assert(std::string(doc["name"].as<const char*>()) == "cyd/button");
    assert(std::string(doc["data"].as<const char*>()) == "short_press");
    assert(std::string(doc["fleet"].as<const char*>()) == "lab");
    assert(doc["private"].as<bool>() == true);
  }
  {
    std::string json = buildSubscribeFrame("cyd/", "lab");
    JsonDocument doc;
    assert(!deserializeJson(doc, json));
    assert(std::string(doc["type"].as<const char*>()) == "subscribe");
    assert(std::string(doc["prefix"].as<const char*>()) == "cyd/");
    assert(std::string(doc["fleet"].as<const char*>()) == "lab");
  }
  {
    std::string json = buildUnsubscribeFrame("cyd/");
    JsonDocument doc;
    assert(!deserializeJson(doc, json));
    assert(std::string(doc["type"].as<const char*>()) == "unsubscribe");
    assert(std::string(doc["prefix"].as<const char*>()) == "cyd/");
  }
  pass("testBuildPublishAndSubscribeFrames");
}

void testBuildVariableSetAndFunctionResultAndPing() {
  {
    std::string json = buildVariableSetFrame("rssi", DeviceValue(-58));
    JsonDocument doc;
    assert(!deserializeJson(doc, json));
    assert(std::string(doc["type"].as<const char*>()) == "variable.set");
    assert(std::string(doc["key"].as<const char*>()) == "rssi");
    assert(doc["value"].as<int>() == -58);
  }
  {
    std::string json = buildFunctionResultFrame("call_1234", 1);
    JsonDocument doc;
    assert(!deserializeJson(doc, json));
    assert(std::string(doc["type"].as<const char*>()) == "function.result");
    assert(std::string(doc["call_id"].as<const char*>()) == "call_1234");
    assert(doc["return_value"].as<int>() == 1);
    assert(doc["error"].isNull());
  }
  {
    std::string json = buildFunctionResultFrame("call_5678", -1, "unknown function");
    JsonDocument doc;
    assert(!deserializeJson(doc, json));
    assert(std::string(doc["type"].as<const char*>()) == "function.result");
    assert(std::string(doc["call_id"].as<const char*>()) == "call_5678");
    assert(doc["return_value"].as<int>() == -1);
    assert(std::string(doc["error"].as<const char*>()) == "unknown function");
  }
  {
    std::string json = buildPingFrame();
    JsonDocument doc;
    assert(!deserializeJson(doc, json));
    assert(std::string(doc["type"].as<const char*>()) == "ping");
  }
  pass("testBuildVariableSetAndFunctionResultAndPing");
}

void testParseIncomingFrames() {
  IncomingFrame frame;

  // connected
  assert(parseIncomingFrame(R"({"type":"connected","client_id":"cli_abcd","device_id":42})", frame));
  assert(frame.type == IncomingFrameType::Connected);
  assert(frame.clientId == "cli_abcd");
  assert(frame.hasDeviceId && frame.deviceId == 42);

  // function.call
  assert(parseIncomingFrame(R"({"type":"function.call","call_id":"call_99","name":"rgb","arg":"cyan"})", frame));
  assert(frame.type == IncomingFrameType::FunctionCall);
  assert(frame.functionCall.callId == "call_99");
  assert(frame.functionCall.name == "rgb");
  assert(frame.functionCall.arg == "cyan");
  assert(!frame.functionCall.traceparent.valid);

  // function.call with traceparent
  assert(parseIncomingFrame(
      R"({"type":"function.call","call_id":"c1","name":"rgb","arg":"","traceparent":"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"})",
      frame));
  assert(frame.functionCall.traceparent.valid);
  assert(frame.functionCall.traceparent.traceId == "4bf92f3577b34da6a3ce929d0e0e4736");
  assert(frame.functionCall.traceparent.parentId == "00f067aa0ba902b7");
  assert(frame.functionCall.traceparent.flags == 1);

  // malformed traceparent is ignored, not fatal
  assert(parseIncomingFrame(
      R"({"type":"function.call","call_id":"c2","name":"rgb","traceparent":"garbage"})", frame));
  assert(frame.type == IncomingFrameType::FunctionCall);
  assert(!frame.functionCall.traceparent.valid);

  // event
  const std::string eventJson =
      R"({"type":"event","event":{"id":101,"name":"cyd/led","data":"blue","source_device_id":7,"source_name":"dashboard","fleet":"default","ttl_seconds":60,"private":true,"published_at":"2026-12-08T03:00:00Z"}})";
  assert(parseIncomingFrame(eventJson, frame));
  assert(frame.type == IncomingFrameType::Event);
  assert(frame.event.id == 101);
  assert(frame.event.name == "cyd/led");
  assert(frame.event.data == "blue");
  assert(frame.event.hasSourceDeviceId && frame.event.sourceDeviceId == 7);
  assert(frame.event.sourceName == "dashboard");
  assert(frame.event.fleet == "default");
  assert(frame.event.ttlSeconds == 60);
  assert(frame.event.isPrivate == true);
  assert(frame.event.publishedAt == "2026-12-08T03:00:00Z");

  // presence
  assert(parseIncomingFrame(R"({"type":"presence","device_id":7,"uid":"cyd-01","online":true})", frame));
  assert(frame.type == IncomingFrameType::Presence);
  assert(frame.presence.deviceId == 7);
  assert(frame.presence.uid == "cyd-01");
  assert(frame.presence.online == true);

  // pong
  assert(parseIncomingFrame(R"({"type":"pong"})", frame));
  assert(frame.type == IncomingFrameType::Pong);

  // error
  assert(parseIncomingFrame(R"({"type":"error","message":"device not found"})", frame));
  assert(frame.type == IncomingFrameType::Error);
  assert(frame.errorMessage == "device not found");

  // ota.update
  const std::string otaJson =
      R"({"type":"ota.update","deployment_id":1,"version":"0.2.0","url":"/api/v1/releases/1/binary","sha256":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855","size_bytes":123456})";
  assert(parseIncomingFrame(otaJson, frame));
  assert(frame.type == IncomingFrameType::OtaUpdate);
  assert(frame.otaUpdate.deploymentId == 1);
  assert(frame.otaUpdate.version == "0.2.0");
  assert(frame.otaUpdate.url == "/api/v1/releases/1/binary");
  assert(frame.otaUpdate.sha256 ==
         "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
  assert(frame.otaUpdate.sizeBytes == 123456);
  assert(!frame.otaUpdate.traceparent.valid);

  assert(parseIncomingFrame(
      R"({"type":"ota.update","deployment_id":2,"version":"0.3.0","url":"/x","traceparent":"00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-00"})",
      frame));
  assert(frame.type == IncomingFrameType::OtaUpdate);
  assert(frame.otaUpdate.traceparent.valid);
  assert(frame.otaUpdate.traceparent.traceId == "0af7651916cd43dd8448eb211c80319c");
  assert(frame.otaUpdate.traceparent.parentId == "b7ad6b7169203331");
  assert(frame.otaUpdate.traceparent.flags == 0);

  assert(parseIncomingFrame(R"({"type":"device.info.request"})", frame));
  assert(frame.type == IncomingFrameType::InfoRequest);

  // invalid json
  assert(!parseIncomingFrame("{broken", frame));

  pass("testParseIncomingFrames");
}

void testParseTraceparent() {
  TraceParent tp;
  assert(parseTraceparent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", tp));
  assert(tp.valid && tp.flags == 1);
  // Future versions may append fields.
  assert(parseTraceparent("01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01-xyz", tp));
  assert(!parseTraceparent("", tp));
  assert(!tp.valid);
  assert(!parseTraceparent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01-x", tp));
  assert(!parseTraceparent("ff-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", tp));
  assert(!parseTraceparent("00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01", tp));
  assert(!parseTraceparent("00-00000000000000000000000000000000-00f067aa0ba902b7-01", tp));
  assert(!parseTraceparent("00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01", tp));
  assert(!parseTraceparent("00_4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", tp));
  pass("testParseTraceparent");
}

void testBuildOtaStatusFrame() {
  {
    std::string json = buildOtaStatusFrame(1, "downloading", 42);
    JsonDocument doc;
    assert(!deserializeJson(doc, json));
    assert(std::string(doc["type"].as<const char*>()) == "ota.status");
    assert(doc["deployment_id"].as<int64_t>() == 1);
    assert(std::string(doc["status"].as<const char*>()) == "downloading");
    assert(doc["progress"].as<int>() == 42);
    assert(std::string(doc["error"].as<const char*>()) == "");
  }
  {
    std::string json = buildOtaStatusFrame(7, "failed", 80, "sha256 mismatch");
    JsonDocument doc;
    assert(!deserializeJson(doc, json));
    assert(std::string(doc["type"].as<const char*>()) == "ota.status");
    assert(doc["deployment_id"].as<int64_t>() == 7);
    assert(std::string(doc["status"].as<const char*>()) == "failed");
    assert(doc["progress"].as<int>() == 80);
    assert(std::string(doc["error"].as<const char*>()) == "sha256 mismatch");
  }
  {
    // Progress clamping [0, 100].
    JsonDocument docLow;
    assert(!deserializeJson(docLow, buildOtaStatusFrame(2, "downloading", -5)));
    assert(docLow["progress"].as<int>() == 0);

    JsonDocument docHigh;
    assert(!deserializeJson(docHigh, buildOtaStatusFrame(2, "rebooting", 150)));
    assert(docHigh["progress"].as<int>() == 100);
  }
  pass("testBuildOtaStatusFrame");
}

void testBuildOtaDownloadUrl() {
  assert(buildOtaDownloadUrl("http://192.168.1.10:8000", "/api/v1/releases/1/binary") ==
         "http://192.168.1.10:8000/api/v1/releases/1/binary");
  assert(buildOtaDownloadUrl("http://192.168.1.10:8000/", "/api/v1/releases/1/binary") ==
         "http://192.168.1.10:8000/api/v1/releases/1/binary");
  assert(buildOtaDownloadUrl("ws://192.168.1.10:8000/api/v1/ws", "/api/v1/releases/1/binary") ==
         "http://192.168.1.10:8000/api/v1/releases/1/binary");
  assert(buildOtaDownloadUrl("wss://cloud.deviceos.io", "/api/v1/releases/2/binary") ==
         "https://cloud.deviceos.io/api/v1/releases/2/binary");
  assert(buildOtaDownloadUrl("https://example.com:8443/iot/", "/api/v1/releases/3/binary") ==
         "https://example.com:8443/iot/api/v1/releases/3/binary");
  assert(buildOtaDownloadUrl("http://192.168.1.10:8000", "https://cdn.example.com/fw.bin") ==
         "https://cdn.example.com/fw.bin");
  assert(buildOtaDownloadUrl("", "/api/v1/releases/1/binary").empty());
  assert(buildOtaDownloadUrl("http://192.168.1.10:8000", "").empty());
  pass("testBuildOtaDownloadUrl");
}

void testMatchEventPrefix() {
  assert(matchEventPrefix("", "anything/here"));
  assert(matchEventPrefix("*", "anything/here"));
  assert(matchEventPrefix("cyd/", "cyd/led"));
  assert(matchEventPrefix("cyd/", "cyd/button"));
  assert(!matchEventPrefix("cyd/", "other/led"));
  assert(!matchEventPrefix("cyd/led", "cyd/"));
  pass("testMatchEventPrefix");
}

}  // namespace

int main() {
  std::cout << "Running DeviceOS protocol unit tests...\n";
  testParseServerUrl();
  testBuildHelloFrame();
  testBuildPublishAndSubscribeFrames();
  testBuildVariableSetAndFunctionResultAndPing();
  testParseIncomingFrames();
  testParseTraceparent();
  testBuildOtaStatusFrame();
  testBuildOtaDownloadUrl();
  testMatchEventPrefix();
  std::cout << "All " << testsPassed << " test suites passed!\n";
  return 0;
}
