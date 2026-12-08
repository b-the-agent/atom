// Ported from AlloyLogger's scope() (https://github.com/alloyrobotics/alloy-logger-arduino),
// MIT License, Copyright (c) 2026 Hugh Phan. See AtomScope.h.

#include "AtomScope.h"

#include <cstdio>
#include <initializer_list>

// Each chip below supplies the same few pieces: which pins the sketch has configured (read from
// its pin registers, minus pads scope() must never probe), how to read a pad level quickly, and
// on ESP32 and ESP8266 an edge-counting interrupt. Any other chip scopes only the pins listed
// with watch(), read with digitalRead() and measured without interrupts.

#if defined(ARDUINO_ARCH_ESP32)
#include "driver/gpio.h"
#include "esp32-hal-psram.h"
#include "soc/gpio_periph.h"
#include "soc/gpio_sig_map.h"
#include "soc/gpio_struct.h"
#include "soc/io_mux_reg.h"
#include "soc/soc_caps.h"

#if defined(CONFIG_IDF_TARGET_ESP32) || defined(CONFIG_IDF_TARGET_ESP32S2) || \
    defined(CONFIG_IDF_TARGET_ESP32S3) || defined(CONFIG_IDF_TARGET_ESP32C3) ||  \
    defined(CONFIG_IDF_TARGET_ESP32C5) || defined(CONFIG_IDF_TARGET_ESP32C6) ||  \
    defined(CONFIG_IDF_TARGET_ESP32H2) || defined(CONFIG_IDF_TARGET_ESP32P4)
#define ATOM_SCOPE_ESP32 1
#endif
#elif defined(ARDUINO_ARCH_ESP8266)
#define ATOM_SCOPE_ESP8266 1
#elif defined(NRF52_SERIES) || defined(NRF52) || defined(NRF52840_XXAA)
#if defined(__ZEPHYR__)
#include <nrfx.h>
#else
#include <nrf.h>
#endif
#define ATOM_SCOPE_NRF52 1
#elif defined(ARDUINO_ARCH_RP2040)
#include "hardware/gpio.h"
#if defined(PICO_CYW43_SUPPORTED)
#include "cyw43_configport.h"
#endif
#define ATOM_SCOPE_RP2 1
#endif

#if defined(ATOM_SCOPE_ESP32) || defined(ATOM_SCOPE_ESP8266)
#define ATOM_SCOPE_ISR 1
#else
#define ATOM_SCOPE_ISR 0
#endif

namespace atom {

namespace {

// A pin toggling more than this per tick is summarized by poll bursts instead of interrupts.
constexpr uint32_t kFastPerTick = 50;
// The ISR disarms itself past this many edges in one tick, bounding an interrupt storm.
constexpr uint32_t kBurstCap = 2000;
// Rows go out at most this often while pins change, and at least this often while idle.
constexpr uint32_t kRowMs = 250;
constexpr uint32_t kHeartbeatMs = 6400;
// Polled pins and the pin scan run once every this many ticks (about 2 s at 100 ms).
constexpr uint16_t kPeriodTicks = 20;
// Field cap per record (Telemetry::kMaxAttrs) / two fields per pin.
constexpr uint8_t kPinsPerRow = Telemetry::kMaxAttrs / 2;

inline uint64_t pinBit(int pin) { return 1ULL << pin; }

// Where a pad's level lives: one bit of an input register, or digitalRead() when unknown.
struct Reader {
  const volatile uint32_t* reg;
  uint32_t mask;
  uint8_t pin;
};

inline bool read(const Reader& r) {
  return r.reg ? (*r.reg & r.mask) != 0 : digitalRead(r.pin) == HIGH;
}

#if defined(ATOM_SCOPE_ESP32)
// ESP32, S2 and S3 name the registers one way (two 32-bit banks, func_sel); the RISC-V chips
// and P4 another (.val, in_sel/out_sel).
#if defined(CONFIG_IDF_TARGET_ESP32) || defined(CONFIG_IDF_TARGET_ESP32S2) || \
    defined(CONFIG_IDF_TARGET_ESP32S3)
inline const volatile uint32_t* inReg(int bank) { return bank ? &GPIO.in1.val : &GPIO.in; }
inline uint32_t outEnabled(int bank) { return bank ? GPIO.enable1.val : GPIO.enable; }
inline uint32_t outSel(int pin) { return GPIO.func_out_sel_cfg[pin].func_sel; }
inline uint32_t inSel(int sig) { return GPIO.func_in_sel_cfg[sig].func_sel; }
#else
#if SOC_GPIO_PIN_COUNT > 32
inline const volatile uint32_t* inReg(int bank) { return bank ? &GPIO.in1.val : &GPIO.in.val; }
inline uint32_t outEnabled(int bank) { return bank ? GPIO.enable1.val : GPIO.enable.val; }
#else
inline const volatile uint32_t* inReg(int) { return &GPIO.in.val; }
inline uint32_t outEnabled(int) { return GPIO.enable.val; }
#endif
inline uint32_t outSel(int pin) { return GPIO.func_out_sel_cfg[pin].out_sel; }
inline uint32_t inSel(int sig) { return GPIO.func_in_sel_cfg[sig].in_sel; }
#endif

constexpr int kPinCount = SOC_GPIO_PIN_COUNT;

// A pad's IO_MUX register. The C5's libraries ship no GPIO_PIN_MUX_REG table, but its pad
// registers sit one word apart in pin order.
inline volatile uint32_t& muxReg(int pin) {
#if defined(CONFIG_IDF_TARGET_ESP32C5)
  return *reinterpret_cast<volatile uint32_t*>(REG_IO_MUX_BASE + 4 * pin);
#else
  return *reinterpret_cast<volatile uint32_t*>(GPIO_PIN_MUX_REG[pin]);
#endif
}

// Pads scope() must never probe: touching a flash or PSRAM bus pad crashes the chip, and the
// console and USB pads carry the serial monitor.
uint64_t reservedPins() {
#if defined(CONFIG_IDF_TARGET_ESP32)
  uint64_t m = (0x3FULL << 6) | pinBit(1) | pinBit(3);  // flash 6-11, UART0 TX/RX
  if (psramFound()) m |= pinBit(16) | pinBit(17);       // WROVER PSRAM clock/cs
#elif defined(CONFIG_IDF_TARGET_ESP32S2) || defined(CONFIG_IDF_TARGET_ESP32S3)
  uint64_t m = (0x7FULL << 26)            // flash/quad PSRAM 26-32
               | pinBit(43) | pinBit(44)        // UART0 TX/RX
               | pinBit(19) | pinBit(20);       // USB D-/D+
#if defined(CONFIG_SPIRAM_MODE_OCT) || defined(CONFIG_ESPTOOLPY_OCT_FLASH)
  m |= 0x1FULL << 33;  // octal PSRAM/flash 33-37
#endif
#elif defined(CONFIG_IDF_TARGET_ESP32C3)
  // flash 12-17, UART0 20/21, USB 18/19
  uint64_t m = (0x3FULL << 12) | pinBit(20) | pinBit(21) | pinBit(18) | pinBit(19);
#elif defined(CONFIG_IDF_TARGET_ESP32C5)
  // flash and PSRAM 15-22, UART0 11/12, USB 13/14
  uint64_t m = (0xFFULL << 15) | pinBit(11) | pinBit(12) | pinBit(13) | pinBit(14);
#elif defined(CONFIG_IDF_TARGET_ESP32C6)
  // flash 24-30, UART0 16/17, USB 12/13
  uint64_t m = (0x7FULL << 24) | pinBit(16) | pinBit(17) | pinBit(12) | pinBit(13);
#elif defined(CONFIG_IDF_TARGET_ESP32H2)
  // flash 15-21, UART0 23/24, USB 26/27
  uint64_t m = (0x7FULL << 15) | pinBit(23) | pinBit(24) | pinBit(26) | pinBit(27);
#else  // ESP32-P4: flash and PSRAM have dedicated pads
  uint64_t m = pinBit(37) | pinBit(38) | pinBit(24) | pinBit(25);  // UART0, USB
#endif
  return m;
}

uint64_t usedPins() {
  const int nSigs = sizeof(GPIO.func_in_sel_cfg) / sizeof(GPIO.func_in_sel_cfg[0]);
  uint64_t inUse = outEnabled(0);
  if (kPinCount > 32) inUse |= static_cast<uint64_t>(outEnabled(1)) << 32;
  for (int p = 0; p < kPinCount; p++) {
    if (outSel(p) != SIG_GPIO_OUT_IDX) inUse |= pinBit(p);
  }
  for (int sig = 0; sig < nSigs; sig++) {
    if (GPIO.func_in_sel_cfg[sig].sig_in_sel && inSel(sig) < static_cast<uint32_t>(kPinCount)) {
      inUse |= pinBit(inSel(sig));
    }
  }
  for (int p = 0; p < kPinCount; p++) {
    if (!GPIO_IS_VALID_GPIO(static_cast<gpio_num_t>(p))) {
      inUse &= ~pinBit(p);
      continue;
    }
    const uint32_t mux = muxReg(p);
#if defined(CONFIG_IDF_TARGET_ESP32)
    // Pins 34-39 have no pulls, so a bare input enable marks a configured input there.
    if ((mux & FUN_IE) && ((mux & (FUN_PU | FUN_PD)) || p >= 34)) inUse |= pinBit(p);
#else
    if ((mux & FUN_IE) && (mux & (FUN_PU | FUN_PD))) inUse |= pinBit(p);
#endif
  }
  return inUse & ~reservedPins();
}

int hwPin(uint8_t pin) {
  return pin < kPinCount && GPIO_IS_VALID_GPIO(static_cast<gpio_num_t>(pin)) ? pin : -1;
}

// Output pads have their input buffer off, so GPIO.in would read nothing. Turning it on is
// harmless. Never pinMode() here: it would undo the matrix routing of peripheral pins.
void prepare(uint8_t pin) { muxReg(pin) |= FUN_IE; }

Reader reader(uint8_t pin) { return {inReg(pin >> 5), 1UL << (pin & 31), pin}; }

void startInterrupts() {
  // ESP_ERR_INVALID_STATE means the sketch already installed the service; share it.
  // attachInterrupt() accepts a service installed here in the same way.
  gpio_install_isr_service(ESP_INTR_FLAG_IRAM);
}

bool sketchInterrupt(uint8_t pin) { return GPIO.pin[pin].int_type != 0; }

inline void IRAM_ATTR disarm(uint8_t pin) { GPIO.pin[pin].int_ena = 0; }

void isrHandler(void* arg);

void attachCounter(uint8_t pin, AtomScope::Isr* isr) {
  gpio_set_intr_type(static_cast<gpio_num_t>(pin), GPIO_INTR_ANYEDGE);
  gpio_isr_handler_add(static_cast<gpio_num_t>(pin), isrHandler, isr);
  gpio_intr_enable(static_cast<gpio_num_t>(pin));
}

// Gives the pin's interrupt back in the state we found it, so a later attach sees it free.
void detachCounter(uint8_t pin) {
  gpio_intr_disable(static_cast<gpio_num_t>(pin));
  gpio_isr_handler_remove(static_cast<gpio_num_t>(pin));
  gpio_set_intr_type(static_cast<gpio_num_t>(pin), GPIO_INTR_DISABLE);
}

#elif defined(ATOM_SCOPE_ESP8266)
// GPIO 0-15 live in the GPIO block; GPIO 16 sits in the RTC block with its own registers.
constexpr int kPinCount = 17;

uint64_t usedPins() {
  uint64_t inUse = 0;
  for (int p = 0; p < 16; p++) {
    const uint32_t fn = GPF(p);
    const uint32_t func =
        ((fn >> GPFFS0) & 1) | (((fn >> GPFFS1) & 1) << 1) | (((fn >> GPFFS2) & 1) << 2);
    // Output enabled, a pull-up, or a peripheral function other than the pad's reset default
    // (UART0 on 1/3, JTAG on 12-15). A plain input looks like every pad at boot: the core's
    // resetPins() makes them all pinMode(INPUT) before setup().
    if ((GPE & (1UL << p)) || (fn & (1UL << GPFPU)) ||
        (func != GPFFS_GPIO(p) && func != 0)) {
      inUse |= pinBit(p);
    }
  }
  if ((GP16E & 1) || (GPF16 & (1UL << GP16FPD))) inUse |= pinBit(16);
  // Flash 6-11 crash the chip if probed; UART0 1/3 carry the serial monitor.
  return inUse & ~((0x3FULL << 6) | pinBit(1) | pinBit(3));
}

int hwPin(uint8_t pin) { return pin < kPinCount ? pin : -1; }

void prepare(uint8_t) {}

Reader reader(uint8_t pin) {
  return pin < 16 ? Reader{&GPI, 1UL << pin, pin} : Reader{&GP16I, 1, pin};
}

void startInterrupts() {}

// GPIO 16 has no interrupt, so it is always polled.
bool sketchInterrupt(uint8_t pin) { return pin >= 16 || (GPC(pin) & (7UL << GPCI)) != 0; }

inline void IRAM_ATTR disarm(uint8_t pin) { GPC(pin) &= ~(0xFUL << GPCI); }

void isrHandler(void* arg);

void attachCounter(uint8_t pin, AtomScope::Isr* isr) {
  attachInterruptArg(pin, isrHandler, isr, CHANGE);
}

void detachCounter(uint8_t pin) { detachInterrupt(pin); }

#elif defined(ATOM_SCOPE_NRF52)
// Pins are numbered port * 32 + pin, so P1.06 is gpio38.
#if defined(NRF_P1)
constexpr int kPinCount = 48;
#else
constexpr int kPinCount = 32;
#endif

NRF_GPIO_Type* port(int pin) {
#if defined(NRF_P1)
  if (pin >= 32) return NRF_P1;
#endif
  return NRF_P0;
}

// Every pad resets to a disconnected input with no pull; anything else was configured.
constexpr uint32_t kResetCnf = GPIO_PIN_CNF_INPUT_Disconnect << GPIO_PIN_CNF_INPUT_Pos;

uint64_t usedPins() {
  uint64_t inUse = 0;
  for (int p = 0; p < kPinCount; p++) {
    if (port(p)->PIN_CNF[p & 31] != kResetCnf) inUse |= pinBit(p);
  }
#if defined(__ZEPHYR__)
  // Zephyr's drivers configure the board's own pads (the Argon's ESP32 link, external flash, the
  // status LED); only the header pins belong to the sketch.
  uint64_t header = 0;
  for (pin_size_t p = 0; p <= A0; p++) header |= pinBit(atomPinGpio(p));
  inUse &= header;
#endif
  return inUse;
}

int hwPin(uint8_t pin) {
#if defined(__ZEPHYR__)
  const int hw = static_cast<int>(atomPinGpio(pin));
#elif defined(ARDUINO_ARCH_MBED)
  const int hw = static_cast<int>(digitalPinToPinName(pin));
#else
  const int hw = pin < PINS_COUNT ? static_cast<int>(g_ADigitalPinMap[pin]) : -1;
#endif
  return hw >= 0 && hw < kPinCount ? hw : -1;
}

// IN only follows a pad whose input buffer is connected; connecting it changes nothing else.
void prepare(uint8_t pin) { port(pin)->PIN_CNF[pin & 31] &= ~GPIO_PIN_CNF_INPUT_Msk; }

Reader reader(uint8_t pin) { return {&port(pin)->IN, 1UL << (pin & 31), pin}; }

#elif defined(ATOM_SCOPE_RP2)
constexpr int kPinCount = NUM_BANK0_GPIOS < 64 ? NUM_BANK0_GPIOS : 64;

// Pads reset with no function selected; pinMode() selects SIO, peripherals select their own.
uint64_t usedPins() {
  uint64_t inUse = 0;
  for (int p = 0; p < kPinCount; p++) {
    if (gpio_get_function(p) != GPIO_FUNC_NULL) inUse |= pinBit(p);
  }
#if defined(PICO_CYW43_SUPPORTED)
  // The radio's own pads, which boards may place anywhere.
  inUse &= ~(pinBit(CYW43_PIN_WL_REG_ON) | pinBit(CYW43_PIN_WL_DATA_IN) |
             pinBit(CYW43_PIN_WL_CLOCK) | pinBit(CYW43_PIN_WL_CS));
#endif
  return inUse;
}

int hwPin(uint8_t pin) { return pin < kPinCount ? pin : -1; }

void prepare(uint8_t pin) { gpio_set_input_enabled(pin, true); }

Reader reader(uint8_t pin) {
#if NUM_BANK0_GPIOS > 32
  if (pin >= 32) return {&sio_hw->gpio_hi_in, 1UL << (pin - 32), pin};
#endif
  return {&sio_hw->gpio_in, 1UL << pin, pin};
}

#else
// Unknown chip: only watch() pins, which are Arduino pin numbers read with digitalRead().
constexpr int kPinCount = 64;
uint64_t usedPins() { return 0; }
int hwPin(uint8_t pin) { return pin < kPinCount ? pin : -1; }
void prepare(uint8_t) {}
Reader reader(uint8_t pin) { return {nullptr, 0, pin}; }
#endif

#if ATOM_SCOPE_ISR
// IRAM so it keeps counting during flash operations. It only increments, and disarms its own
// pin once a tick sees too many edges, so a storm is bounded even if loop() stalls.
void IRAM_ATTR isrHandler(void* arg) {
  auto* c = static_cast<AtomScope::Isr*>(arg);
  c->edges = c->edges + 1;
  if (c->edges - c->tickBase > kBurstCap) disarm(c->pin);
}
#endif

// Counts level transitions by spinning on the input for `us` microseconds. Faithful to about
// 1 MHz on a register read; digitalRead() is slower.
uint32_t pollBurst(uint8_t pin, uint32_t us) {
  const Reader r = reader(pin);
  uint32_t n = 0;
  bool last = read(r);
  const uint32_t t0 = micros();
  while (static_cast<uint32_t>(micros() - t0) < us) {
    const bool v = read(r);
    if (v != last) {
      ++n;
      last = v;
    }
  }
  return n;
}

}  // namespace

bool AtomScope::discovers() {
#if defined(ATOM_SCOPE_ESP32) || defined(ATOM_SCOPE_ESP8266) || \
    defined(ATOM_SCOPE_NRF52) || defined(ATOM_SCOPE_RP2)
  return true;
#else
  return false;
#endif
}

void AtomScope::watch(uint8_t pin) {
  const int hw = hwPin(pin);
  if (hw < 0) return;
  explicit_ |= pinBit(hw);
  if (started_) add(static_cast<uint8_t>(hw));
}

void AtomScope::begin() {
  if (started_) return;
  started_ = true;
  lastPeriodicMs_ = millis();
#if ATOM_SCOPE_ISR
  startInterrupts();
#endif
  scan();
}

// Which pins does this sketch use? Read the hardware's own configuration: software outputs,
// pins routed to peripherals, and configured inputs. Cheap enough to re-run every couple of
// seconds to catch late pinMode() calls.
void AtomScope::scan() {
  // Listed pins first, so discovered ones never crowd them out of the table.
  for (const uint64_t pins : {explicit_, usedPins()}) {
    for (int p = 0; p < kPinCount; p++) {
      if ((pins >> p) & 1) add(static_cast<uint8_t>(p));
    }
  }
}

void AtomScope::add(uint8_t pin) {
  if (count_ >= ATOM_SCOPE_MAX_PINS || ((mask_ >> pin) & 1)) return;
  prepare(pin);
  Pin& p = pins_[count_++];
  p.pin = pin;
  p.mode = New;
  p.polledOnly = false;
  p.last = read(reader(pin));
  p.quiet = 0;
  p.sampled = 0;
  p.hz = 0;
  p.prevEdges = 0;
  p.isr.edges = 0;
  p.isr.tickBase = 0;
  p.isr.pin = pin;
  mask_ |= pinBit(pin);
}

// Attaches our edge counter unless the sketch already has an interrupt on this pin. Alloy
// attaches unconditionally, which replaces a sketch's attachInterrupt() handler (a button, say);
// here such pins are polled only, as is every pin on chips without our interrupt.
bool AtomScope::attach(Pin& p) {
#if ATOM_SCOPE_ISR
  if (p.polledOnly || sketchInterrupt(p.pin)) {
    p.polledOnly = true;
    return false;
  }
  p.prevEdges = p.isr.edges;
  p.isr.tickBase = p.isr.edges;
  attachCounter(p.pin, &p.isr);
  p.mode = Counted;
  return true;
#else
  p.polledOnly = true;
  return false;
#endif
}

void AtomScope::detach(Pin& p) {
#if ATOM_SCOPE_ISR
  detachCounter(p.pin);
#endif
  p.mode = Polled;
  p.quiet = 0;
  p.sampled = 0;
}

// Poll first and attach an interrupt only to a provably slow pin, so a 26 MHz SPI clock is
// detected in 1 ms and never gets an interrupt at all.
void AtomScope::classify(Pin& p) {
  const uint32_t transitions = pollBurst(p.pin, 1000);
  if (transitions >= 2 || !attach(p)) {
    p.mode = Polled;
    p.hz = transitions * 500.0f;  // transitions per ms * 1000 / 2
  }
}

void AtomScope::tick(Telemetry& telemetry, uint32_t now, uint32_t tickMs) {
  if (!started_) return;
  ++ticks_;
  const bool periodic = ticks_ % kPeriodTicks == 0;
  if (periodic) scan();
  const float tickSec = (tickMs ? tickMs : 100) / 1000.0f;
  // Ticks run late when loop() does, so rate the tick-sampled changes over the real window.
  const float windowSec = periodic ? (now - lastPeriodicMs_) / 1000.0f : 0;
  if (periodic) lastPeriodicMs_ = now;

  uint64_t levels = 0;
  for (uint8_t i = 0; i < count_; i++) {
    Pin& p = pins_[i];
    const bool level = read(reader(p.pin));
    if (level) levels |= pinBit(p.pin);
    const bool changed = level != p.last;
    p.last = level;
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
      continue;
    }
    if (changed && p.sampled < UINT16_MAX) ++p.sampled;
    if (!periodic) continue;
    // A fast pin shows edges within the 1 ms burst; a slow one shows up as level changes
    // between ticks, which count exactly while it toggles slower than half the tick rate.
    const uint32_t transitions = pollBurst(p.pin, 1000);
    const float hz = transitions >= 2   ? transitions * 500.0f
                     : windowSec > 0 ? p.sampled / (2.0f * windowSec)
                                     : 0;
    p.sampled = 0;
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

  if (levels != levels_) pending_ = true;

  const uint32_t sinceRow = now - lastRowMs_;
  if ((pending_ && sinceRow >= kRowMs) || sinceRow >= kHeartbeatMs) {
    emit(telemetry, levels);
    levels_ = levels;
    lastRowMs_ = now;
    pending_ = false;
  }
}

// One "io" record per kPinsPerRow pins, all stamped with the same time.
void AtomScope::emit(Telemetry& telemetry, uint64_t levels) {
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

}  // namespace atom
