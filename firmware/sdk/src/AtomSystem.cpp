#include "AtomSystem.h"

#include <sys/time.h>

#if defined(ESP32)
#include <WiFi.h>
#include <esp_attr.h>
#include <esp_system.h>
#include <esp_timer.h>
#elif defined(ESP8266)
#include <ESP8266WiFi.h>
#include <user_interface.h>
#elif defined(__ZEPHYR__)
#include <sys_malloc.h>
#include <zephyr/drivers/hwinfo.h>
#include <zephyr/kernel.h>
#include <zephyr/linker/section_tags.h>
#include <zephyr/version.h>
#endif

namespace atom {

namespace {

constexpr uint32_t kRetainedMagic = 0xD05AFE11;
constexpr uint32_t kFlagSafeMode = 1;
// Anything earlier means the clock was never set (it starts at 1970 on boot).
constexpr int64_t kMinValidUnixMs = 1577836800000LL;  // 2020-01-01

struct RetainedState {
  uint32_t magic;
  uint32_t flags;
  uint32_t data;
  int32_t reason;
  uint32_t check;
};

uint32_t retainedCheck(const RetainedState& s) {
  return ~(s.flags ^ s.data ^ static_cast<uint32_t>(s.reason));
}

#if defined(ESP32)
RTC_NOINIT_ATTR RetainedState gRetained;
#elif defined(ESP8266)
// The last 20 bytes of the 512-byte RTC user memory; eboot uses the start of it.
constexpr uint32_t kRtcOffsetBlocks = 123;
#elif defined(__ZEPHYR__)
__noinit RetainedState gRetained;
#else
RetainedState gRetained;
#endif

bool readRetained(RetainedState& out) {
#if defined(ESP8266)
  if (!ESP.rtcUserMemoryRead(kRtcOffsetBlocks, reinterpret_cast<uint32_t*>(&out), sizeof(out))) {
    return false;
  }
#else
  out = gRetained;
#endif
  return out.magic == kRetainedMagic && out.check == retainedCheck(out);
}

void writeRetained(const RetainedState& state) {
#if defined(ESP8266)
  RetainedState copy = state;
  ESP.rtcUserMemoryWrite(kRtcOffsetBlocks, reinterpret_cast<uint32_t*>(&copy), sizeof(copy));
#else
  gRetained = state;
#endif
}

void hardwareResetReason(BootInfo& info) {
  using namespace particle;
#if defined(ESP32)
  switch (esp_reset_reason()) {
    case ESP_RST_POWERON:
      info.reason = RESET_REASON_POWER_DOWN;
      info.wireReason = "power_on";
      return;
    case ESP_RST_EXT:
      info.reason = RESET_REASON_PIN_RESET;
      info.wireReason = "external";
      return;
    case ESP_RST_SW:
      info.reason = RESET_REASON_USER;
      info.wireReason = "software";
      return;
    case ESP_RST_PANIC:
      info.reason = RESET_REASON_PANIC;
      info.wireReason = "panic";
      return;
    case ESP_RST_INT_WDT:
      info.reason = RESET_REASON_WATCHDOG;
      info.wireReason = "interrupt_watchdog";
      return;
    case ESP_RST_TASK_WDT:
      info.reason = RESET_REASON_WATCHDOG;
      info.wireReason = "task_watchdog";
      return;
    case ESP_RST_WDT:
      info.reason = RESET_REASON_WATCHDOG;
      info.wireReason = "watchdog";
      return;
    case ESP_RST_DEEPSLEEP:
      info.reason = RESET_REASON_POWER_MANAGEMENT;
      info.wireReason = "deep_sleep";
      return;
    case ESP_RST_BROWNOUT:
      info.reason = RESET_REASON_POWER_BROWNOUT;
      info.wireReason = "brownout";
      return;
    case ESP_RST_SDIO:
      info.reason = RESET_REASON_UNKNOWN;
      info.wireReason = "sdio";
      return;
    default:
      info.reason = RESET_REASON_UNKNOWN;
      info.wireReason = "unknown";
      return;
  }
#elif defined(ESP8266)
  const rst_info* rst = ESP.getResetInfoPtr();
  switch (rst ? rst->reason : static_cast<uint32_t>(REASON_DEFAULT_RST)) {
    case REASON_DEFAULT_RST:
      info.reason = RESET_REASON_POWER_DOWN;
      info.wireReason = "power_on";
      return;
    case REASON_WDT_RST:
      info.reason = RESET_REASON_WATCHDOG;
      info.wireReason = "watchdog";
      return;
    case REASON_EXCEPTION_RST:
      info.reason = RESET_REASON_PANIC;
      info.wireReason = "panic";
      return;
    case REASON_SOFT_WDT_RST:
      info.reason = RESET_REASON_WATCHDOG;
      info.wireReason = "task_watchdog";
      return;
    case REASON_SOFT_RESTART:
      info.reason = RESET_REASON_USER;
      info.wireReason = "software";
      return;
    case REASON_DEEP_SLEEP_AWAKE:
      info.reason = RESET_REASON_POWER_MANAGEMENT;
      info.wireReason = "deep_sleep";
      return;
    case REASON_EXT_SYS_RST:
      info.reason = RESET_REASON_PIN_RESET;
      info.wireReason = "external";
      return;
    default:
      info.reason = RESET_REASON_UNKNOWN;
      info.wireReason = "unknown";
      return;
  }
#elif defined(__ZEPHYR__)
  uint32_t cause = 0;
  hwinfo_get_reset_cause(&cause);
  hwinfo_clear_reset_cause();
  // Checked most specific first: a pin reset can follow a lockup or a watchdog.
  if (cause & RESET_WATCHDOG) {
    info.reason = RESET_REASON_WATCHDOG;
    info.wireReason = "watchdog";
  } else if (cause & RESET_CPU_LOCKUP) {
    info.reason = RESET_REASON_PANIC;
    info.wireReason = "panic";
  } else if (cause & RESET_SOFTWARE) {
    info.reason = RESET_REASON_USER;
    info.wireReason = "software";
  } else if (cause & RESET_LOW_POWER_WAKE) {
    info.reason = RESET_REASON_POWER_MANAGEMENT;
    info.wireReason = "deep_sleep";
  } else if (cause & RESET_PIN) {
    info.reason = RESET_REASON_PIN_RESET;
    info.wireReason = "external";
  } else if (cause & RESET_BROWNOUT) {
    info.reason = RESET_REASON_POWER_BROWNOUT;
    info.wireReason = "brownout";
  } else if (cause == 0 || (cause & RESET_POR)) {
    info.reason = RESET_REASON_POWER_DOWN;
    info.wireReason = "power_on";
  } else {
    info.reason = RESET_REASON_UNKNOWN;
    info.wireReason = "unknown";
  }
#else
  info.reason = RESET_REASON_UNKNOWN;
  info.wireReason = "unknown";
#endif
}

const char* wireReasonFor(int reason) {
  using namespace particle;
  switch (reason) {
    case RESET_REASON_UPDATE:
      return "update";
    case RESET_REASON_SAFE_MODE:
      return "safe_mode";
    case RESET_REASON_FACTORY_RESET:
      return "factory_reset";
    case RESET_REASON_PANIC:
      return "panic";
    default:
      return "user";
  }
}

}  // namespace

const BootInfo& bootInfo() {
  static BootInfo info;
  static bool loaded = false;
  if (loaded) {
    return info;
  }
  loaded = true;
  hardwareResetReason(info);

  RetainedState retained;
  if (readRetained(retained)) {
    // Retained state only describes the software restart that wrote it.
    if (info.wireReason == "software") {
      info.reason = retained.reason;
      info.wireReason = wireReasonFor(retained.reason);
      info.data = retained.data;
      info.safeMode = (retained.flags & kFlagSafeMode) != 0;
    }
    RetainedState cleared = {};
    writeRetained(cleared);
  }
  return info;
}

void retainForNextBoot(int reason, uint32_t data, bool safeMode) {
  RetainedState state;
  state.magic = kRetainedMagic;
  state.flags = safeMode ? kFlagSafeMode : 0;
  state.data = data;
  state.reason = reason;
  state.check = retainedCheck(state);
  writeRetained(state);
}

uint64_t systemMillis64() {
#if defined(ESP32)
  return static_cast<uint64_t>(esp_timer_get_time() / 1000);
#elif defined(ESP8266)
  return micros64() / 1000;
#elif defined(__ZEPHYR__)
  return static_cast<uint64_t>(k_uptime_get());
#else
  return millis();
#endif
}

uint32_t systemUptimeSeconds() {
  return static_cast<uint32_t>(systemMillis64() / 1000);
}

#ifdef __ZEPHYR__
namespace {
sys_memory_stats heapStats() {
  sys_memory_stats stats = {};
  malloc_runtime_stats_get(&stats);
  return stats;
}
}  // namespace
#endif

uint32_t systemFreeMemory() {
#if defined(ESP32) || defined(ESP8266)
  return ESP.getFreeHeap();
#elif defined(__ZEPHYR__)
  return heapStats().free_bytes;
#else
  return 0;
#endif
}

uint32_t systemTotalMemory() {
#if defined(ESP32)
  return ESP.getHeapSize();
#elif defined(__ZEPHYR__)
  const sys_memory_stats stats = heapStats();
  return stats.free_bytes + stats.allocated_bytes;
#else
  return 0;
#endif
}

bool setSystemClockMs(int64_t unixMs) {
#if defined(ESP32) || defined(ESP8266) || defined(__ZEPHYR__)
  if (unixMs < kMinValidUnixMs) {
    return false;
  }
  struct timeval tv;
  tv.tv_sec = static_cast<time_t>(unixMs / 1000);
  tv.tv_usec = static_cast<suseconds_t>((unixMs % 1000) * 1000);
  return settimeofday(&tv, nullptr) == 0;
#else
  (void)unixMs;
  return false;
#endif
}

int64_t systemClockMs() {
  struct timeval tv;
  if (gettimeofday(&tv, nullptr) != 0) {
    return 0;
  }
  const int64_t ms = static_cast<int64_t>(tv.tv_sec) * 1000 + tv.tv_usec / 1000;
  return ms >= kMinValidUnixMs ? ms : 0;
}

std::map<std::string, DeviceValue> systemDescription() {
  std::map<std::string, DeviceValue> sys;
  sys["sdk_version"] = DeviceValue(ATOM_SDK_VERSION);
#if defined(ESP32)
  sys["platform"] = DeviceValue("esp32");
  sys["chip"] = DeviceValue(ESP.getChipModel());
  sys["chip_revision"] = DeviceValue(static_cast<int>(ESP.getChipRevision()));
  sys["cpu_mhz"] = DeviceValue(static_cast<uint32_t>(ESP.getCpuFreqMHz()));
  sys["core_version"] = DeviceValue(ESP.getSdkVersion());
#elif defined(ESP8266)
  sys["platform"] = DeviceValue("esp8266");
  sys["chip"] = DeviceValue("ESP8266");
  sys["cpu_mhz"] = DeviceValue(static_cast<uint32_t>(ESP.getCpuFreqMHz()));
  sys["core_version"] = DeviceValue(ESP.getCoreVersion().c_str());
#elif defined(__ZEPHYR__)
  sys["platform"] = DeviceValue(ATOM_PLATFORM);
  sys["chip"] = DeviceValue("nRF52840");
  sys["cpu_mhz"] = DeviceValue(static_cast<uint32_t>(64));
  sys["core_version"] = DeviceValue("Zephyr " KERNEL_VERSION_STRING);
  sys["flash_size"] = DeviceValue(static_cast<uint32_t>(1024 * 1024));
#endif
#if defined(ESP32) || defined(ESP8266)
  sys["mac"] = DeviceValue(WiFi.macAddress().c_str());
  sys["flash_size"] = DeviceValue(static_cast<uint32_t>(ESP.getFlashChipSize()));
  sys["app_size"] = DeviceValue(static_cast<uint32_t>(ESP.getSketchSize()));
  sys["app_hash"] = DeviceValue(ESP.getSketchMD5().c_str());
#endif
  return sys;
}

}  // namespace atom
