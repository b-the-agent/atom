#ifndef DEVICE_OS_OTA_H
#define DEVICE_OS_OTA_H

#include <Arduino.h>

#include <cstdint>
#include <functional>
#include <string>

#include "DeviceOSProtocol.h"

namespace deviceos {

struct OtaProgress {
  int64_t deploymentId = 0;
  std::string version;
  std::string status;  // downloading | flashing | rebooting | succeeded | failed
  int progress = 0;    // 0..100
  std::string error;
};

using OtaProgressCallback = std::function<void(const OtaProgress&)>;

class DeviceOSOTA {
 public:
  struct Result {
    bool ok = false;
    std::string error;
    std::string computedSha256;
  };

  // Streams the firmware image from serverUrl + update.url, verifies SHA-256 before
  // committing the partition with Update.end(true), and reports status transitions via
  // onProgress. Caller is responsible for flushing WebSocket frames and rebooting.
  static Result performUpdate(
      const OtaUpdate& update,
      const std::string& serverUrl,
      const std::string& deviceToken,
      OtaProgressCallback onProgress = nullptr,
      Stream* logStream = nullptr);
};

}  // namespace deviceos

#endif  // DEVICE_OS_OTA_H
