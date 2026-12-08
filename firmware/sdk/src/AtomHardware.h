// AtomHardware.h — pins that components drive and read. The pin calls go through `hal`, which
// AtomHardware.cpp implements with Arduino's digitalWrite, analogWrite and digitalRead; host
// tests supply their own.

#ifndef ATOM_HARDWARE_H
#define ATOM_HARDWARE_H

#include <cstdint>

namespace atom {

// Which level means on. Most boards' built-in LEDs, and buttons wired to ground, are ActiveLow.
enum class Polarity { ActiveHigh, ActiveLow };

namespace hal {
void outputMode(uint8_t pin);
void inputMode(uint8_t pin, bool pullUp);
void writeDigital(uint8_t pin, bool high);
void writePwm(uint8_t pin, uint8_t duty);  // 0-255
bool readDigital(uint8_t pin);
// A square wave at `hz` on a passive buzzer; 0 silences it.
void tone(uint8_t pin, uint16_t hz);
// Servo pulses of `us` microseconds every 20 ms; 0 stops them so the servo goes limp.
void servo(uint8_t pin, uint16_t us);
// Counts rising edges on `pin` from an interrupt, for pulses too fast for loop() (flow meters,
// rain gauges, fan tachometers). Returns a slot for takePulses(), or -1 when all 8 are used.
int attachPulseCounter(uint8_t pin, bool pullUp);
uint32_t takePulses(int slot);  // since the last call
// Decodes a quadrature encoder on two pins from interrupts. Returns a slot for takeSteps(), or
// -1 when all 4 are used.
int attachQuadrature(uint8_t pinA, uint8_t pinB, bool pullUp);
int32_t takeSteps(int slot);  // signed, since the last call
}  // namespace hal

// Anything a component can drive: a pin, a PWM channel, a relay, a motor driver. Subclass it and
// implement write() for other hardware.
class Output {
 public:
  virtual ~Output() = default;
  // 0 is off, 1 is full on.
  virtual void write(float level) = 0;
  void set(bool on) { write(on ? 1.0f : 0.0f); }
  void on() { set(true); }
  void off() { set(false); }
};

// A pin that is on or off: a relay, a transistor, an LED without dimming. Any level above 0 is on.
class DigitalOutput : public Output {
 public:
  explicit DigitalOutput(uint8_t pin, Polarity polarity = Polarity::ActiveHigh)
      : pin_(pin), activeLow_(polarity == Polarity::ActiveLow) {}
  void write(float level) override {
    if (!ready_) {
      hal::outputMode(pin_);
      ready_ = true;
    }
    hal::writeDigital(pin_, (level > 0.0f) != activeLow_);
  }

 private:
  uint8_t pin_;
  bool activeLow_;
  bool ready_ = false;
};

// A dimmable pin, driven with PWM: an LED, a fan, a motor through a driver.
class PwmOutput : public Output {
 public:
  explicit PwmOutput(uint8_t pin, Polarity polarity = Polarity::ActiveHigh)
      : pin_(pin), activeLow_(polarity == Polarity::ActiveLow) {}
  void write(float level) override {
    if (!ready_) {
      hal::outputMode(pin_);
      ready_ = true;
    }
    if (level < 0.0f) level = 0.0f;
    if (level > 1.0f) level = 1.0f;
    const uint8_t duty = static_cast<uint8_t>(level * 255.0f + 0.5f);
    hal::writePwm(pin_, activeLow_ ? 255 - duty : duty);
  }

 private:
  uint8_t pin_;
  bool activeLow_;
  bool ready_ = false;
};

using Relay = DigitalOutput;
using DimmableLed = PwmOutput;

// A passive buzzer driven with tone(): any level above 0 sounds `hz`. For an active buzzer, which
// beeps on its own when powered, use a DigitalOutput.
class ToneOutput : public Output {
 public:
  explicit ToneOutput(uint8_t pin, uint16_t hz = 2700) : pin_(pin), hz_(hz) {}
  void setFrequency(uint16_t hz) { hz_ = hz; }
  void write(float level) override { hal::tone(pin_, level > 0.0f ? hz_ : 0); }

 private:
  uint8_t pin_;
  uint16_t hz_;
};

// A hobby servo: level 0 is minUs and level 1 is maxUs (1000-2000 us by default; many servos
// reach their full 180 degrees at 500-2500).
class ServoOutput : public Output {
 public:
  explicit ServoOutput(uint8_t pin, uint16_t minUs = 1000, uint16_t maxUs = 2000)
      : pin_(pin), minUs_(minUs), maxUs_(maxUs) {}
  void write(float level) override {
    if (level < 0.0f) level = 0.0f;
    if (level > 1.0f) level = 1.0f;
    hal::servo(pin_, static_cast<uint16_t>(minUs_ + (maxUs_ - minUs_) * level + 0.5f));
  }
  // Stops the pulses, so the servo stops holding its position and stops drawing current.
  void release() { hal::servo(pin_, 0); }

 private:
  uint8_t pin_;
  uint16_t minUs_;
  uint16_t maxUs_;
};

// A row of addressable pixels, such as a NeoPixel strip (see StatusDisplays.h for that one).
class PixelOutput {
 public:
  virtual ~PixelOutput() = default;
  virtual uint16_t count() const = 0;
  virtual void setPixel(uint16_t index, uint32_t rgb) = 0;
  virtual void show() = 0;
};

}  // namespace atom

#endif  // ATOM_HARDWARE_H
