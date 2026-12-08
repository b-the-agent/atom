// Ported from AlloyLogger's scope() (https://github.com/alloyrobotics/alloy-logger-arduino),
// MIT License, Copyright (c) 2026 Hugh Phan.
//
// A software oscilloscope: every GPIO the sketch configured, streamed change-driven on the "io"
// channel as gpioN (pad level) and gpioN_hz (toggle frequency). On ESP32 (all variants), ESP8266,
// nRF52 and RP2040/RP2350, pins are discovered from the chip's own pin registers, so peripheral
// pins (I2C, SPI, PWM) show up too. On other chips, list the pins with watch(). On ESP32 and
// ESP8266 slow pins are edge-counted by a tiny ISR; everywhere else, and for fast pins, a 1 ms
// poll burst and the level seen at each tick measure the frequency instead.

#ifndef ATOM_SCOPE_H
#define ATOM_SCOPE_H

#include <Arduino.h>

#include "AtomTelemetry.h"

#ifndef ATOM_SCOPE_MAX_PINS
#define ATOM_SCOPE_MAX_PINS 16
#endif

namespace atom {

class AtomScope {
 public:
  // True on chips whose pin registers scope() can read to find the sketch's pins.
  static bool discovers();

  // Also scope this Arduino pin number, whether or not discovery finds it.
  void watch(uint8_t pin);
  bool watching() const { return explicit_ != 0; }

  void begin();
  // Call every tickMs (100 by default). Emits "io" rows on change, at most every rowMs,
  // and a heartbeat row when nothing changes for a while.
  void tick(Telemetry& telemetry, uint32_t now, uint32_t tickMs);
  uint8_t pinCount() const { return count_; }

  // Interrupt state shared with the ISR.
  struct Isr {
    volatile uint32_t edges;
    volatile uint32_t tickBase;
    uint8_t pin;
  };

 private:
  enum Mode : uint8_t { Counted, Polled, New };
  struct Pin {
    uint8_t pin;
    Mode mode;
    bool polledOnly;  // the sketch owns this pin's interrupt, or the chip has none for us
    bool last;        // level at the previous tick
    uint8_t quiet;
    uint16_t sampled;  // level changes seen at ticks since the last periodic poll
    float hz;
    uint32_t prevEdges;
    Isr isr;
  };

  void scan();
  void add(uint8_t pin);
  void classify(Pin& p);
  bool attach(Pin& p);
  void detach(Pin& p);
  void emit(Telemetry& telemetry, uint64_t levels);

  Pin pins_[ATOM_SCOPE_MAX_PINS];
  uint8_t count_ = 0;
  uint64_t mask_ = 0;
  uint64_t explicit_ = 0;
  uint64_t levels_ = 0;
  uint16_t ticks_ = 0;
  uint32_t lastRowMs_ = 0;
  uint32_t lastPeriodicMs_ = 0;
  bool pending_ = false;
  bool started_ = false;
};

}  // namespace atom

#endif  // ATOM_SCOPE_H
