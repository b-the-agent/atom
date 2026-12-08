#include "DeviceOSOTA.h"

#include "DeviceOSLed.h"

#include <algorithm>
#include <cctype>
#include <cstdio>
#include <vector>

#ifdef ESP32
#include <HTTPClient.h>
#include <Update.h>
#include <WiFiClient.h>
#include <WiFiClientSecure.h>
#if defined(__has_include) && __has_include(<mbedtls/sha256.h>)
#include <mbedtls/sha256.h>
#include <mbedtls/version.h>
#define DEVICEOS_OTA_USE_MBEDTLS 1
#elif defined(__has_include) && __has_include(<SHA2Builder.h>)
#include <SHA2Builder.h>
#define DEVICEOS_OTA_USE_SHA2BUILDER 1
#else
#error "No SHA-256 implementation available on this ESP32 core"
#endif
#endif

namespace deviceos {

namespace {

void emitProgress(
    const OtaProgressCallback& cb,
    const OtaUpdate& update,
    const std::string& status,
    int progress,
    const std::string& error = "") {
  if (!cb) {
    return;
  }
  OtaProgress p;
  p.deploymentId = update.deploymentId;
  p.version = update.version;
  p.status = status;
  p.progress = progress;
  p.error = error;
  cb(p);
}

#ifdef ESP32

constexpr size_t kOtaChunkSize = 4096;
constexpr uint32_t kOtaConnectTimeoutMs = 15000;
constexpr uint32_t kOtaReadTimeoutMs = 15000;
constexpr uint32_t kOtaProgressIntervalMs = 1000;
constexpr int kOtaProgressStepPct = 10;

class Sha256Hasher {
 public:
  Sha256Hasher() {
#if defined(DEVICEOS_OTA_USE_MBEDTLS)
    mbedtls_sha256_init(&ctx_);
#if defined(MBEDTLS_VERSION_MAJOR) && (MBEDTLS_VERSION_MAJOR >= 3)
    mbedtls_sha256_starts(&ctx_, 0);
#else
    mbedtls_sha256_starts_ret(&ctx_, 0);
#endif
#elif defined(DEVICEOS_OTA_USE_SHA2BUILDER)
    builder_.begin();
#endif
  }

  ~Sha256Hasher() {
#if defined(DEVICEOS_OTA_USE_MBEDTLS)
    mbedtls_sha256_free(&ctx_);
#endif
  }

  void update(const uint8_t* data, size_t len) {
#if defined(DEVICEOS_OTA_USE_MBEDTLS)
#if defined(MBEDTLS_VERSION_MAJOR) && (MBEDTLS_VERSION_MAJOR >= 3)
    mbedtls_sha256_update(&ctx_, data, len);
#else
    mbedtls_sha256_update_ret(&ctx_, data, len);
#endif
#elif defined(DEVICEOS_OTA_USE_SHA2BUILDER)
    builder_.add(data, len);
#endif
  }

  std::string finishHex() {
    uint8_t digest[32];
#if defined(DEVICEOS_OTA_USE_MBEDTLS)
#if defined(MBEDTLS_VERSION_MAJOR) && (MBEDTLS_VERSION_MAJOR >= 3)
    mbedtls_sha256_finish(&ctx_, digest);
#else
    mbedtls_sha256_finish_ret(&ctx_, digest);
#endif
#elif defined(DEVICEOS_OTA_USE_SHA2BUILDER)
    builder_.calculate();
    builder_.getBytes(digest);
#endif
    static constexpr char kHex[] = "0123456789abcdef";
    std::string out;
    out.reserve(64);
    for (uint8_t b : digest) {
      out.push_back(kHex[(b >> 4) & 0x0F]);
      out.push_back(kHex[b & 0x0F]);
    }
    return out;
  }

 private:
#if defined(DEVICEOS_OTA_USE_MBEDTLS)
  mbedtls_sha256_context ctx_;
#elif defined(DEVICEOS_OTA_USE_SHA2BUILDER)
  SHA256Builder builder_;
#endif
};

std::string toLowerAscii(std::string s) {
  std::transform(s.begin(), s.end(), s.begin(), [](unsigned char c) {
    return static_cast<char>(std::tolower(c));
  });
  return s;
}

bool startsWithIgnoreCase(const std::string& s, const char* prefix) {
  size_t i = 0;
  while (prefix[i] != '\0') {
    if (i >= s.size()) {
      return false;
    }
    if (std::tolower(static_cast<unsigned char>(s[i])) !=
        std::tolower(static_cast<unsigned char>(prefix[i]))) {
      return false;
    }
    ++i;
  }
  return true;
}

#endif  // ESP32

}  // namespace

DeviceOSOTA::Result DeviceOSOTA::performUpdate(
    const OtaUpdate& update,
    const std::string& serverUrl,
    const std::string& deviceToken,
    OtaProgressCallback onProgress,
    Stream* logStream) {
  Result result;

#ifndef ESP32
  (void)serverUrl;
  (void)deviceToken;
  result.error = "OTA unsupported on this platform";
  if (logStream) {
    logStream->println(F("[DeviceOS][OTA] OTA unsupported on this platform."));
  }
  emitProgress(onProgress, update, "failed", 0, result.error);
  return result;
#else
  auto fail = [&](const std::string& reason, int pct) -> Result {
    result.ok = false;
    result.error = reason;
    if (logStream) {
      logStream->print(F("[DeviceOS][OTA] Failed: "));
      logStream->println(reason.c_str());
    }
    emitProgress(onProgress, update, "failed", pct, reason);
    return result;
  };

  const std::string downloadUrl = buildOtaDownloadUrl(serverUrl, update.url);
  if (downloadUrl.empty()) {
    return fail("invalid OTA download URL", 0);
  }

  if (logStream) {
    logStream->print(F("[DeviceOS][OTA] Starting update to v"));
    logStream->print(update.version.c_str());
    logStream->print(F(" from "));
    logStream->println(downloadUrl.c_str());
  }

  emitProgress(onProgress, update, "downloading", 0);

  HTTPClient http;
  http.setConnectTimeout(kOtaConnectTimeoutMs);
  http.setTimeout(kOtaReadTimeoutMs);
  http.setFollowRedirects(HTTPC_STRICT_FOLLOW_REDIRECTS);

  const char* headerKeys[] = {"X-Firmware-SHA256"};
  http.collectHeaders(headerKeys, 1);

  WiFiClient plainClient;
  WiFiClientSecure secureClient;
  bool began = false;
  if (startsWithIgnoreCase(downloadUrl, "https://")) {
    secureClient.setInsecure();
    began = http.begin(secureClient, downloadUrl.c_str());
  } else {
    began = http.begin(plainClient, downloadUrl.c_str());
  }

  if (!began) {
    return fail("failed to initialize HTTP client", 0);
  }

  if (!deviceToken.empty()) {
    http.addHeader("Authorization", String("Bearer ") + deviceToken.c_str());
  }

  const int httpCode = http.GET();
  if (httpCode != HTTP_CODE_OK) {
    std::string err;
    if (httpCode < 0) {
      err = "HTTP connection error: " + std::string(http.errorToString(httpCode).c_str());
    } else {
      err = "unexpected HTTP status: " + std::to_string(httpCode);
    }
    http.end();
    return fail(err, 0);
  }

  const int contentLength = http.getSize();
  size_t expectedTotal = 0;
  if (contentLength > 0) {
    expectedTotal = static_cast<size_t>(contentLength);
  } else if (update.sizeBytes > 0) {
    expectedTotal = static_cast<size_t>(update.sizeBytes);
  }

  std::string expectedSha = update.sha256;
  if (expectedSha.empty() && http.hasHeader("X-Firmware-SHA256")) {
    expectedSha = std::string(http.header("X-Firmware-SHA256").c_str());
  }

  const size_t updateBeginSize = expectedTotal > 0 ? expectedTotal : UPDATE_SIZE_UNKNOWN;
  if (!Update.begin(updateBeginSize, U_FLASH)) {
    const std::string err =
        "Update.begin failed: " + std::string(Update.errorString());
    http.end();
    return fail(err, 0);
  }

  // Heap-allocate the chunk buffer so we do not overflow ESP32's 8 KB loopTask stack.
  std::vector<uint8_t> buffer(kOtaChunkSize);
  Sha256Hasher hasher;

  WiFiClient* stream = http.getStreamPtr();
  size_t written = 0;
  uint32_t lastDataMs = millis();
  uint32_t lastProgressMs = lastDataMs;
  int lastReportedPct = 0;

  while ((http.connected() || stream->available() > 0) &&
         (expectedTotal == 0 || written < expectedTotal)) {
    // The download blocks loop(), so keep the firmware-update signal blinking from here.
    LEDService::instance().update(millis());
    const size_t available = static_cast<size_t>(stream->available());
    if (available > 0) {
      size_t toRead = std::min(available, buffer.size());
      if (expectedTotal > 0 && written + toRead > expectedTotal) {
        toRead = expectedTotal - written;
      }

      const size_t bytesRead = stream->readBytes(buffer.data(), toRead);
      if (bytesRead > 0) {
        lastDataMs = millis();
        hasher.update(buffer.data(), bytesRead);

        const size_t bytesWritten = Update.write(buffer.data(), bytesRead);
        if (bytesWritten != bytesRead) {
          const std::string err =
              "Update.write failed: " + std::string(Update.errorString());
          Update.abort();
          http.end();
          return fail(err, lastReportedPct);
        }

        written += bytesWritten;

        int pct = 0;
        if (expectedTotal > 0) {
          pct = static_cast<int>((static_cast<uint64_t>(written) * 100ULL) / expectedTotal);
          if (pct > 99) {
            pct = 99;
          }
        }

        const uint32_t now = millis();
        if (pct >= lastReportedPct + kOtaProgressStepPct ||
            (now - lastProgressMs) >= kOtaProgressIntervalMs) {
          lastReportedPct = pct;
          lastProgressMs = now;
          if (logStream) {
            logStream->printf(
                "[DeviceOS][OTA] Downloading: %d%% (%u / %u bytes)\n",
                pct,
                static_cast<unsigned>(written),
                static_cast<unsigned>(expectedTotal));
          }
          emitProgress(onProgress, update, "downloading", pct);
        }
      }
    } else {
      if ((millis() - lastDataMs) >= kOtaReadTimeoutMs) {
        Update.abort();
        http.end();
        return fail("download timed out", lastReportedPct);
      }
      delay(1);
    }
  }

  http.end();

  if (written == 0) {
    Update.abort();
    return fail("empty firmware binary", 0);
  }
  if (expectedTotal > 0 && written != expectedTotal) {
    Update.abort();
    char buf[96];
    std::snprintf(
        buf,
        sizeof(buf),
        "incomplete download: got %u of %u bytes",
        static_cast<unsigned>(written),
        static_cast<unsigned>(expectedTotal));
    return fail(buf, lastReportedPct);
  }

  emitProgress(onProgress, update, "flashing", 100);

  result.computedSha256 = hasher.finishHex();
  if (!expectedSha.empty()) {
    const std::string expectedLower = toLowerAscii(expectedSha);
    if (result.computedSha256 != expectedLower) {
      Update.abort();
      if (logStream) {
        logStream->print(F("[DeviceOS][OTA] SHA-256 mismatch! expected="));
        logStream->print(expectedLower.c_str());
        logStream->print(F(" got="));
        logStream->println(result.computedSha256.c_str());
      }
      return fail("sha256 mismatch", 100);
    }
  }

  if (!Update.end(true)) {
    const std::string err =
        "Update.end failed: " + std::string(Update.errorString());
    Update.abort();
    return fail(err, 100);
  }

  if (logStream) {
    logStream->printf(
        "[DeviceOS][OTA] Flashed %u bytes successfully (sha256=%s). Rebooting...\n",
        static_cast<unsigned>(written),
        result.computedSha256.c_str());
  }

  result.ok = true;
  emitProgress(onProgress, update, "rebooting", 100);
  return result;
#endif  // ESP32
}

}  // namespace deviceos
