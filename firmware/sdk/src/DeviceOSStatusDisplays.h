#ifndef DEVICE_OS_STATUS_DISPLAYS_H
#define DEVICE_OS_STATUS_DISPLAYS_H

#include <Adafruit_NeoPixel.h>
#include <Arduino.h>

#include "DeviceOSLed.h"

namespace deviceos {

// The status LED on one NeoPixel (WS2812 or compatible).
class StatusNeoPixel : public StatusDisplay {
 public:
  // Drives its own strip of `count` pixels on `pin` and shows the status on pixel `index`.
  explicit StatusNeoPixel(
      int16_t pin,
      uint16_t index = 0,
      uint16_t count = 1,
      neoPixelType type = NEO_GRB + NEO_KHZ800);
  // Shows the status on pixel `index` of a strip the sketch also drives. Leave that pixel alone.
  StatusNeoPixel(Adafruit_NeoPixel& strip, uint16_t index);

  void begin() override;
  void show(uint8_t r, uint8_t g, uint8_t b) override;
  // A strip the sketch also writes can't be shown from the LED thread mid-write.
  bool threadSafe() const override { return &strip_ == &own_; }

 private:
  Adafruit_NeoPixel own_;
  Adafruit_NeoPixel& strip_;
  uint16_t index_;
};

// The status LED on one single-color LED, dimmed with PWM. Shows the brightest channel, so every
// signal is visible and patterns (blinking, breathing) carry the meaning.
class StatusMonoLed : public StatusDisplay {
 public:
  explicit StatusMonoLed(uint8_t pin, bool activeLow = false);

  void begin() override;
  void show(uint8_t r, uint8_t g, uint8_t b) override;

 private:
  uint8_t pin_;
  bool activeLow_;
};

}  // namespace deviceos

#endif  // DEVICE_OS_STATUS_DISPLAYS_H
