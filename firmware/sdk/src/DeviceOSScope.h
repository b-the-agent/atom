// Ported from AlloyLogger's scope() (https://github.com/alloyrobotics/alloy-logger-arduino),
// MIT License, Copyright (c) 2026 Hugh Phan.
//
// A software oscilloscope: every GPIO the sketch configured, streamed change-driven on the "io"
// channel as gpioN (pad level) and gpioN_hz (toggle frequency). Pins are discovered from the
// chip's own GPIO matrix and IO_MUX registers, so peripheral pins (I2C, SPI, PWM) show up too.
// Slow pins are edge-counted by a tiny ISR; fast pins never get one and are measured by a 1 ms
// poll burst instead. Supported on ESP32, ESP32-S3 and ESP32-C3; elsewhere it finds no pins.

#ifndef DEVICE_OS_SCOPE_H
#define DEVICE_OS_SCOPE_H

#include <Arduino.h>

#include "DeviceOSTelemetry.h"

#ifndef DEVICEOS_SCOPE_MAX_PINS
#ifdef ARDUINO_ARCH_ESP32
#define DEVICEOS_SCOPE_MAX_PINS 16
#else
#define DEVICEOS_SCOPE_MAX_PINS 1  // unsupported here; keep the unused table small
#endif
#endif

namespace deviceos {

class DeviceOSScope {
 public:
  // True on chips whose GPIO registers scope() knows how to read.
  static bool supported();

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
  enum Mode : uint8_t { Counted, Fast, New };
  struct Pin {
    uint8_t pin;
    Mode mode;
    bool polledOnly;  // the sketch owns this pin's interrupt; never attach ours
    uint8_t quiet;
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

  Pin pins_[DEVICEOS_SCOPE_MAX_PINS];
  uint8_t count_ = 0;
  uint64_t mask_ = 0;
  uint64_t levels_ = 0;
  uint16_t ticks_ = 0;
  uint32_t lastRowMs_ = 0;
  bool pending_ = false;
  bool started_ = false;
};

}  // namespace deviceos

#endif  // DEVICE_OS_SCOPE_H
