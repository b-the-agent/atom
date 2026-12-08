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
#elif defined(ESP8266)
#include <ESP8266HTTPClient.h>
#include <ESP8266WiFi.h>
#include <Updater.h>
#include <WiFiClientSecure.h>
#include <bearssl/bearssl_hash.h>
#define DEVICEOS_OTA_USE_BEARSSL 1
#endif

#if defined(ESP32) || defined(ESP8266)
#define DEVICEOS_HAS_OTA 1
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

#ifdef DEVICEOS_HAS_OTA

// The ESP8266 shares ~40 KB of heap with the WebSocket's TLS session, so it reads smaller chunks.
#ifdef ESP8266
constexpr size_t kOtaChunkSize = 1024;
#else
constexpr size_t kOtaChunkSize = 4096;
#endif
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
#elif defined(DEVICEOS_OTA_USE_BEARSSL)
    br_sha256_init(&ctx_);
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
#elif defined(DEVICEOS_OTA_USE_BEARSSL)
    br_sha256_update(&ctx_, data, len);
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
#elif defined(DEVICEOS_OTA_USE_BEARSSL)
    br_sha256_out(&ctx_, digest);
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
#elif defined(DEVICEOS_OTA_USE_BEARSSL)
  br_sha256_context ctx_;
#endif
};

std::string updateError() {
#ifdef ESP32
  return Update.errorString();
#else
  return Update.getErrorString().c_str();
#endif
}

void abortUpdate() {
#ifdef ESP32
  Update.abort();
#else
  // The ESP8266 Updater has no abort(); an MD5 that cannot match makes end() discard the image.
  Update.setMD5("00000000000000000000000000000000");
  Update.end(true);
#endif
}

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

#endif  // DEVICEOS_HAS_OTA

}  // namespace

DeviceOSOTA::Result DeviceOSOTA::performUpdate(
    const OtaUpdate& update,
    const std::string& serverUrl,
    const std::string& deviceToken,
    OtaProgressCallback onProgress,
    Stream* logStream) {
  Result result;

#ifndef DEVICEOS_HAS_OTA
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
    logStream->print(downloadUrl.c_str());
    logStream->print(F(" (free heap "));
    logStream->print(ESP.getFreeHeap());
    logStream->println(F(")"));
  }

  emitProgress(onProgress, update, "downloading", 0);

  HTTPClient http;
#ifdef ESP32
  http.setConnectTimeout(kOtaConnectTimeoutMs);
#endif
  http.setTimeout(kOtaReadTimeoutMs);
  http.setFollowRedirects(HTTPC_STRICT_FOLLOW_REDIRECTS);

  const char* headerKeys[] = {"X-Firmware-SHA256"};
  http.collectHeaders(headerKeys, 1);

  WiFiClient plainClient;
  WiFiClientSecure secureClient;
  bool began = false;
  if (startsWithIgnoreCase(downloadUrl, "https://")) {
    secureClient.setInsecure();
#ifdef ESP8266
    // A 512-byte send buffer instead of 16 KB; the download only sends one GET.
    secureClient.setBufferSizes(16384, 512);
#endif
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

#ifdef ESP32
  const size_t updateBeginSize = expectedTotal > 0 ? expectedTotal : UPDATE_SIZE_UNKNOWN;
#else
  const size_t updateBeginSize = expectedTotal > 0 ? expectedTotal : ESP.getFreeSketchSpace();
#endif
  if (!Update.begin(updateBeginSize, U_FLASH)) {
    const std::string err =
        "Update.begin failed: " + updateError();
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
              "Update.write failed: " + updateError();
          abortUpdate();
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
        abortUpdate();
        http.end();
        return fail("download timed out", lastReportedPct);
      }
      delay(1);
    }
  }

  http.end();

  if (written == 0) {
    abortUpdate();
    return fail("empty firmware binary", 0);
  }
  if (expectedTotal > 0 && written != expectedTotal) {
    abortUpdate();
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
      abortUpdate();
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
        "Update.end failed: " + updateError();
    abortUpdate();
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
#endif  // DEVICEOS_HAS_OTA
}

}  // namespace deviceos
