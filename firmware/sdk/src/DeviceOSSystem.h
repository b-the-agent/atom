#ifndef DEVICE_OS_SYSTEM_H
#define DEVICE_OS_SYSTEM_H

#include <Arduino.h>

#include <chrono>
#include <cstdint>
#include <map>
#include <string>

#include "DeviceOSProtocol.h"

#define DEVICEOS_SDK_VERSION "1.1.0"
#define DEVICEOS_SDK_VERSION_NUMBER 0x01010000

namespace deviceos {

using system_event_t = uint32_t;

// Particle Device OS names. DeviceOS.h brings these into the global namespace unless
// DEVICEOS_NO_PARTICLE_ALIASES is defined.
namespace particle {

using deviceos::ContentType;
using deviceos::system_event_t;

// System.on() events, with Particle's bit values.
constexpr system_event_t setup_begin = 1u << 1;
constexpr system_event_t setup_update = 1u << 2;
constexpr system_event_t setup_end = 1u << 3;
constexpr system_event_t setup_all = setup_begin | setup_update | setup_end;
constexpr system_event_t wifi_listen_begin = setup_begin;
constexpr system_event_t wifi_listen_end = setup_end;
constexpr system_event_t network_status = 1u << 5;
constexpr system_event_t cloud_status = 1u << 6;
constexpr system_event_t firmware_update = 1u << 8;
constexpr system_event_t firmware_update_pending = 1u << 9;
constexpr system_event_t reset_pending = 1u << 10;
constexpr system_event_t reset = 1u << 11;
constexpr system_event_t time_changed = 1u << 14;
// Not in Particle: the cloud asked the device to identify itself (param 1 start, 0 stop).
constexpr system_event_t signal_status = 1u << 24;
constexpr system_event_t all_events = 0xFFFFFFFFu;

// System event `param` values.
enum SystemEventsParam : int {
  network_status_connecting = 6,
  network_status_connected = 7,
  network_status_disconnecting = 10,
  network_status_disconnected = 11,

  cloud_status_disconnected = 0,
  cloud_status_connecting = 1,
  cloud_status_connected = 8,
  cloud_status_disconnecting = 9,

  firmware_update_failed = -1,
  firmware_update_begin = 0,
  firmware_update_complete = 1,
  firmware_update_progress = 2,

  time_changed_manually = 0,
  time_changed_sync = 1,
};

// System.resetReason() values.
enum ResetReason : int {
  RESET_REASON_NONE = 0,
  RESET_REASON_UNKNOWN = 10,
  RESET_REASON_PIN_RESET = 20,
  RESET_REASON_POWER_MANAGEMENT = 30,
  RESET_REASON_POWER_DOWN = 40,
  RESET_REASON_POWER_BROWNOUT = 50,
  RESET_REASON_WATCHDOG = 60,
  RESET_REASON_UPDATE = 70,
  RESET_REASON_UPDATE_ERROR = 80,
  RESET_REASON_UPDATE_TIMEOUT = 90,
  RESET_REASON_FACTORY_RESET = 100,
  RESET_REASON_SAFE_MODE = 110,
  RESET_REASON_DFU_MODE = 120,
  RESET_REASON_PANIC = 130,
  RESET_REASON_USER = 140,
  RESET_REASON_CONFIG_UPDATE = 150,
};

enum class UpdateStatus : int {
  UNKNOWN = 0,
  NOT_AVAILABLE = 1,
  PENDING = 2,
  IN_PROGRESS = 3,
};

constexpr int SYSTEM_ERROR_NONE = 0;
constexpr int SYSTEM_ERROR_NOT_SUPPORTED = -120;
constexpr int SYSTEM_ERROR_INVALID_ARGUMENT = -160;
constexpr int SYSTEM_ERROR_INVALID_STATE = -210;

// Particle.publishVitals(NOW) sends immediately without changing the period.
constexpr int NOW = -1;

class PublishFlags {
 public:
  constexpr PublishFlags() : bits_(0) {}
  constexpr explicit PublishFlags(uint8_t bits) : bits_(bits) {}
  constexpr PublishFlags operator|(PublishFlags other) const {
    return PublishFlags(static_cast<uint8_t>(bits_ | other.bits_));
  }
  constexpr bool has(PublishFlags flag) const {
    return flag.bits_ != 0 && (bits_ & flag.bits_) == flag.bits_;
  }

 private:
  uint8_t bits_;
};

constexpr PublishFlags PUBLIC(0x00);
constexpr PublishFlags PRIVATE(0x01);
constexpr PublishFlags NO_ACK(0x02);
constexpr PublishFlags WITH_ACK(0x08);

class CloudDisconnectOptions {
 public:
  // Send device.goodbye (reason "user") before closing; wait up to timeout() for publish acks.
  CloudDisconnectOptions& graceful(bool enabled) {
    graceful_ = enabled;
    return *this;
  }
  CloudDisconnectOptions& timeout(uint32_t ms) {
    timeoutMs_ = ms;
    return *this;
  }
  CloudDisconnectOptions& timeout(std::chrono::milliseconds ms) {
    return timeout(static_cast<uint32_t>(ms.count()));
  }
  // Keep auto-connect on, so the client reconnects right away.
  CloudDisconnectOptions& reconnect(bool enabled) {
    reconnect_ = enabled;
    return *this;
  }
  // Accepted for Particle compatibility; WebSocket sessions have no resumption state.
  CloudDisconnectOptions& clearSession(bool) { return *this; }

  bool graceful() const { return graceful_; }
  uint32_t timeout() const { return timeoutMs_; }
  bool reconnect() const { return reconnect_; }

 private:
  bool graceful_ = true;
  uint32_t timeoutMs_ = 1000;
  bool reconnect_ = false;
};

enum class SystemSleepMode : uint8_t {
  NONE,
  STOP,             // ESP32 light sleep: RAM kept, execution continues after sleep()
  ULTRA_LOW_POWER,  // same as STOP on ESP32
  HIBERNATE,        // deep sleep: the device resets on wake
};

enum class SystemSleepWakeupReason : uint8_t {
  UNKNOWN,
  BY_GPIO,
  BY_RTC,
};

class SystemSleepConfiguration {
 public:
  static constexpr uint8_t kMaxGpios = 4;

  SystemSleepConfiguration& mode(SystemSleepMode mode) {
    mode_ = mode;
    return *this;
  }
  SystemSleepConfiguration& duration(uint32_t ms) {
    durationMs_ = ms;
    return *this;
  }
  SystemSleepConfiguration& duration(std::chrono::milliseconds ms) {
    return duration(static_cast<uint32_t>(ms.count()));
  }
  // mode is RISING, FALLING or CHANGE (ESP32 also ONLOW / ONHIGH).
  SystemSleepConfiguration& gpio(int pin, int mode) {
    if (gpioCount_ < kMaxGpios) {
      gpioPins_[gpioCount_] = pin;
      gpioModes_[gpioCount_] = mode;
      ++gpioCount_;
    } else {
      overflow_ = true;
    }
    return *this;
  }

  SystemSleepMode sleepMode() const { return mode_; }
  uint32_t sleepDuration() const { return durationMs_; }
  uint8_t gpioCount() const { return gpioCount_; }
  int gpioPin(uint8_t i) const { return gpioPins_[i]; }
  int gpioMode(uint8_t i) const { return gpioModes_[i]; }
  bool valid() const {
    return mode_ != SystemSleepMode::NONE && !overflow_ && (durationMs_ > 0 || gpioCount_ > 0);
  }

 private:
  SystemSleepMode mode_ = SystemSleepMode::NONE;
  uint32_t durationMs_ = 0;
  int gpioPins_[kMaxGpios] = {};
  int gpioModes_[kMaxGpios] = {};
  uint8_t gpioCount_ = 0;
  bool overflow_ = false;
};

using SleepConfiguration = SystemSleepConfiguration;

class SystemSleepResult {
 public:
  SystemSleepResult() = default;
  SystemSleepResult(SystemSleepWakeupReason reason, int pin, int error)
      : reason_(reason), pin_(pin), error_(error) {}

  SystemSleepWakeupReason wakeupReason() const { return reason_; }
  int wakeupPin() const { return pin_; }
  int error() const { return error_; }

 private:
  SystemSleepWakeupReason reason_ = SystemSleepWakeupReason::UNKNOWN;
  int pin_ = -1;
  int error_ = SYSTEM_ERROR_NONE;
};

}  // namespace particle

using particle::CloudDisconnectOptions;
using particle::PublishFlags;
using particle::SystemSleepConfiguration;
using particle::SystemSleepResult;

// Why this boot happened, read once from the chip and from state retained across the reset.
struct BootInfo {
  int reason = particle::RESET_REASON_UNKNOWN;
  std::string wireReason;  // power_on, software, panic, brownout, deep_sleep, user, update, ...
  uint32_t data = 0;
  bool safeMode = false;
};

const BootInfo& bootInfo();
// Survives a software restart (RTC memory), not a power cycle.
void retainForNextBoot(int reason, uint32_t data, bool safeMode);
uint64_t systemMillis64();
uint32_t systemUptimeSeconds();
uint32_t systemFreeMemory();
// Total heap in bytes, or 0 where the platform does not report it (ESP8266).
uint32_t systemTotalMemory();
// Sets the system clock (settimeofday). Returns false where unsupported.
bool setSystemClockMs(int64_t unixMs);
// Unix time in ms, or 0 while the clock has never been set.
int64_t systemClockMs();
// Platform, chip, MAC, flash size, app hash and SDK version for device.hello's `system`.
std::map<std::string, DeviceValue> systemDescription();

}  // namespace deviceos

#endif  // DEVICE_OS_SYSTEM_H
