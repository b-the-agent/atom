// Ported from AlloyLogger's scope() (https://github.com/alloyrobotics/alloy-logger-arduino),
// MIT License, Copyright (c) 2026 Hugh Phan. See DeviceOSScope.h.

#include "DeviceOSScope.h"

#include <cstdio>

#if defined(ARDUINO_ARCH_ESP32)
#include "driver/gpio.h"
#include "esp32-hal-psram.h"
#include "soc/gpio_periph.h"
#include "soc/gpio_sig_map.h"
#include "soc/gpio_struct.h"
#include "soc/io_mux_reg.h"
#endif

// scope() reads the GPIO matrix registers directly. Chips differ in pin count (one or two 32-bit
// banks), register field names, and which pads belong to flash, PSRAM, the serial console and
// native USB.
#if defined(ARDUINO_ARCH_ESP32) && (defined(CONFIG_IDF_TARGET_ESP32) || defined(CONFIG_IDF_TARGET_ESP32S3))
#define DEVICEOS_SCOPE_PINS 1
static inline uint64_t gpioIn() { return (static_cast<uint64_t>(GPIO.in1.val) << 32) | GPIO.in; }
static inline uint64_t gpioOutEnabled() {
  return (static_cast<uint64_t>(GPIO.enable1.val) << 32) | GPIO.enable;
}
static inline volatile uint32_t* gpioInReg(uint8_t pin) { return pin < 32 ? &GPIO.in : &GPIO.in1.val; }
static inline uint32_t outSel(int pin) { return GPIO.func_out_sel_cfg[pin].func_sel; }
static inline uint32_t inSel(int sig) { return GPIO.func_in_sel_cfg[sig].func_sel; }
#elif defined(ARDUINO_ARCH_ESP32) && defined(CONFIG_IDF_TARGET_ESP32C3)
#define DEVICEOS_SCOPE_PINS 1
static inline uint64_t gpioIn() { return GPIO.in.val; }
static inline uint64_t gpioOutEnabled() { return GPIO.enable.val; }
static inline volatile uint32_t* gpioInReg(uint8_t) { return &GPIO.in.val; }
static inline uint32_t outSel(int pin) { return GPIO.func_out_sel_cfg[pin].out_sel; }
static inline uint32_t inSel(int sig) { return GPIO.func_in_sel_cfg[sig].in_sel; }
#else
#define DEVICEOS_SCOPE_PINS 0
#endif

namespace deviceos {

namespace {

// A pin toggling more than this per tick is summarized by poll bursts instead of interrupts.
constexpr uint32_t kFastPerTick = 50;
// The ISR disarms itself past this many edges in one tick, bounding an interrupt storm.
constexpr uint32_t kBurstCap = 2000;
// Rows go out at most this often while pins change, and at least this often while idle.
constexpr uint32_t kRowMs = 250;
constexpr uint32_t kHeartbeatMs = 6400;
// Field cap per record (Telemetry::kMaxAttrs) / two fields per pin.
constexpr uint8_t kPinsPerRow = Telemetry::kMaxAttrs / 2;

#if DEVICEOS_SCOPE_PINS
// Pads scope() must never probe: touching a flash or PSRAM bus pad crashes the chip, and the
// console and USB pads carry the serial monitor.
uint64_t reservedPins() {
#if defined(CONFIG_IDF_TARGET_ESP32)
  uint64_t m = (0x3FULL << 6) | (1ULL << 1) | (1ULL << 3);  // flash 6-11, UART0 TX/RX
  if (psramFound()) m |= (1ULL << 16) | (1ULL << 17);       // WROVER PSRAM clock/cs
#elif defined(CONFIG_IDF_TARGET_ESP32S3)
  uint64_t m = (0x7FULL << 26)                  // flash/quad PSRAM 26-32
               | (1ULL << 43) | (1ULL << 44)    // UART0 TX/RX
               | (1ULL << 19) | (1ULL << 20);   // USB D-/D+
#if defined(CONFIG_SPIRAM_MODE_OCT) || defined(CONFIG_ESPTOOLPY_OCT_FLASH)
  m |= 0x1FULL << 33;  // octal PSRAM/flash 33-37
#endif
#else  // ESP32-C3
  uint64_t m = (0x3FULL << 12)                  // flash 12-17
               | (1ULL << 20) | (1ULL << 21)    // UART0 RX/TX
               | (1ULL << 18) | (1ULL << 19);   // USB D-/D+
#endif
  return m;
}

// Counts level transitions by spinning on the input register for `us` microseconds. Faithful to
// about 1 MHz; it undercounts above that.
uint32_t pollBurst(uint8_t pin, uint32_t us) {
  uint32_t n = 0;
  const uint32_t bit = 1UL << (pin & 31);
  volatile uint32_t* reg = gpioInReg(pin);
  bool last = (*reg & bit) != 0;
  const uint32_t t0 = micros();
  while (static_cast<uint32_t>(micros() - t0) < us) {
    const bool v = (*reg & bit) != 0;
    if (v != last) {
      ++n;
      last = v;
    }
  }
  return n;
}

// IRAM so it keeps counting during flash operations. It only increments, and clears its own
// int_ena once a tick sees too many edges, so a storm is bounded even if loop() stalls.
void IRAM_ATTR isrHandler(void* arg) {
  auto* c = static_cast<DeviceOSScope::Isr*>(arg);
  c->edges = c->edges + 1;
  if (c->edges - c->tickBase > kBurstCap) GPIO.pin[c->pin].int_ena = 0;
}
#endif

}  // namespace

bool DeviceOSScope::supported() { return DEVICEOS_SCOPE_PINS != 0; }

void DeviceOSScope::begin() {
#if DEVICEOS_SCOPE_PINS
  if (started_) return;
  started_ = true;
  // ESP_ERR_INVALID_STATE means the sketch already installed the service; share it.
  // attachInterrupt() accepts a service installed here in the same way.
  gpio_install_isr_service(ESP_INTR_FLAG_IRAM);
  scan();
#endif
}

// Which pins does this sketch use? Read the hardware's own configuration: software outputs, pins
// routed to peripherals through the GPIO matrix in either direction, and inputs with a pull.
// Cheap enough to re-run every couple of seconds to catch late pinMode() calls.
void DeviceOSScope::scan() {
#if DEVICEOS_SCOPE_PINS
  const int nPins = SOC_GPIO_PIN_COUNT;
  const int nSigs = sizeof(GPIO.func_in_sel_cfg) / sizeof(GPIO.func_in_sel_cfg[0]);
  uint64_t inUse = gpioOutEnabled();
  for (int p = 0; p < nPins; p++) {
    if (outSel(p) != SIG_GPIO_OUT_IDX) inUse |= 1ULL << p;
  }
  for (int sig = 0; sig < nSigs; sig++) {
    if (GPIO.func_in_sel_cfg[sig].sig_in_sel && inSel(sig) < static_cast<uint32_t>(nPins)) {
      inUse |= 1ULL << inSel(sig);
    }
  }
  for (int p = 0; p < nPins; p++) {
    if (!GPIO_IS_VALID_GPIO(static_cast<gpio_num_t>(p))) continue;
    const uint32_t mux = REG_READ(GPIO_PIN_MUX_REG[p]);
#if defined(CONFIG_IDF_TARGET_ESP32)
    // Pins 34-39 have no pulls, so a bare input enable marks a configured input there.
    if ((mux & FUN_IE) && ((mux & (FUN_PU | FUN_PD)) || p >= 34)) inUse |= 1ULL << p;
#else
    if ((mux & FUN_IE) && (mux & (FUN_PU | FUN_PD))) inUse |= 1ULL << p;
#endif
  }
  inUse &= ~reservedPins();
  for (int p = 0; p < nPins; p++) {
    if (((inUse >> p) & 1) && GPIO_IS_VALID_GPIO(static_cast<gpio_num_t>(p))) {
      add(static_cast<uint8_t>(p));
    }
  }
#endif
}

void DeviceOSScope::add(uint8_t pin) {
#if DEVICEOS_SCOPE_PINS
  if (count_ >= DEVICEOS_SCOPE_MAX_PINS || ((mask_ >> pin) & 1)) return;
  Pin& p = pins_[count_++];
  p.pin = pin;
  p.mode = New;
  p.polledOnly = false;
  p.quiet = 0;
  p.hz = 0;
  p.prevEdges = 0;
  p.isr.edges = 0;
  p.isr.tickBase = 0;
  p.isr.pin = pin;
  mask_ |= 1ULL << pin;
  // Output pads have their input buffer off, so GPIO.in would read nothing. Turning it on is
  // harmless. Never pinMode() here: it would undo the matrix routing of peripheral pins.
  PIN_INPUT_ENABLE(GPIO_PIN_MUX_REG[pin]);
#else
  (void)pin;
#endif
}

// Attaches our edge counter unless the sketch already has an interrupt on this pin. Alloy
// attaches unconditionally, which replaces a sketch's attachInterrupt() handler (a button, say);
// here such pins are measured by poll bursts only.
bool DeviceOSScope::attach(Pin& p) {
#if DEVICEOS_SCOPE_PINS
  if (p.polledOnly || GPIO.pin[p.pin].int_type != 0) {
    p.polledOnly = true;
    return false;
  }
  p.prevEdges = p.isr.edges;
  p.isr.tickBase = p.isr.edges;
  gpio_set_intr_type(static_cast<gpio_num_t>(p.pin), GPIO_INTR_ANYEDGE);
  gpio_isr_handler_add(static_cast<gpio_num_t>(p.pin), isrHandler, &p.isr);
  gpio_intr_enable(static_cast<gpio_num_t>(p.pin));
  p.mode = Counted;
  return true;
#else
  (void)p;
  return false;
#endif
}

// Gives the pin's interrupt back in the state we found it, so a later attach() sees it free.
void DeviceOSScope::detach(Pin& p) {
#if DEVICEOS_SCOPE_PINS
  gpio_intr_disable(static_cast<gpio_num_t>(p.pin));
  gpio_isr_handler_remove(static_cast<gpio_num_t>(p.pin));
  gpio_set_intr_type(static_cast<gpio_num_t>(p.pin), GPIO_INTR_DISABLE);
#endif
  p.mode = Fast;
  p.quiet = 0;
}

// Poll first and attach an interrupt only to a provably slow pin, so a 26 MHz SPI clock is
// detected in 1 ms and never gets an interrupt at all.
void DeviceOSScope::classify(Pin& p) {
#if DEVICEOS_SCOPE_PINS
  const uint32_t transitions = pollBurst(p.pin, 1000);
  if (transitions >= 2 || !attach(p)) {
    p.mode = Fast;
    p.hz = transitions * 500.0f;  // transitions per ms * 1000 / 2
  }
#else
  (void)p;
#endif
}

void DeviceOSScope::tick(Telemetry& telemetry, uint32_t now, uint32_t tickMs) {
#if DEVICEOS_SCOPE_PINS
  if (!started_) return;
  ++ticks_;
  const bool periodic = ticks_ % 20 == 0;  // about every 2 s at 100 ms ticks
  if (periodic) scan();
  const float tickSec = (tickMs ? tickMs : 100) / 1000.0f;

  for (uint8_t i = 0; i < count_; i++) {
    Pin& p = pins_[i];
    if (p.mode == New) {
      classify(p);
      pending_ = true;
      continue;
    }
    if (p.mode == Counted) {
      const uint32_t edges = p.isr.edges;
      const uint32_t delta = edges - p.prevEdges;
      p.prevEdges = edges;
      p.isr.tickBase = edges;
      if (delta > kFastPerTick) detach(p);
      const float hz = delta / (2.0f * tickSec);
      if (delta > 0 || hz != p.hz) pending_ = true;
      p.hz = hz;
    } else if (periodic) {
      const uint32_t transitions = pollBurst(p.pin, 1000);
      const float hz = transitions * 500.0f;
      if (hz != p.hz) pending_ = true;
      p.hz = hz;
      // Quiet for a while: go back to edge-accurate counting if the pin is ours to take.
      if (transitions == 0 && !p.polledOnly && ++p.quiet >= 3) {
        p.quiet = 0;
        attach(p);
      } else if (transitions != 0) {
        p.quiet = 0;
      }
    }
  }

  const uint64_t levels = gpioIn() & mask_;
  if (levels != levels_) pending_ = true;

  const uint32_t sinceRow = now - lastRowMs_;
  if ((pending_ && sinceRow >= kRowMs) || sinceRow >= kHeartbeatMs) {
    emit(telemetry, levels);
    levels_ = levels;
    lastRowMs_ = now;
    pending_ = false;
  }
#else
  (void)telemetry;
  (void)now;
  (void)tickMs;
#endif
}

// One "io" record per kPinsPerRow pins, all stamped with the same time.
void DeviceOSScope::emit(Telemetry& telemetry, uint64_t levels) {
  char field[16];
  for (uint8_t start = 0; start < count_; start += kPinsPerRow) {
    TelemetryRecord row = telemetry.record("io");
    for (uint8_t i = start; i < count_ && i < start + kPinsPerRow; i++) {
      const Pin& p = pins_[i];
      std::snprintf(field, sizeof(field), "gpio%u", static_cast<unsigned>(p.pin));
      row.set(field, static_cast<int>((levels >> p.pin) & 1));
      std::snprintf(field, sizeof(field), "gpio%u_hz", static_cast<unsigned>(p.pin));
      row.set(field, p.hz);
    }
  }
}

}  // namespace deviceos
