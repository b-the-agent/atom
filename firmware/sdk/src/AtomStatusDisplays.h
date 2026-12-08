#ifndef ATOM_STATUS_DISPLAYS_H
#define ATOM_STATUS_DISPLAYS_H

#include <Adafruit_NeoPixel.h>
#include <Arduino.h>

#include "AtomHardware.h"
#include "AtomLed.h"

namespace atom {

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
  StatusMonoLed(uint8_t pin, Polarity polarity)
      : StatusMonoLed(pin, polarity == Polarity::ActiveLow) {}

  void begin() override;
  void show(uint8_t r, uint8_t g, uint8_t b) override;

 private:
  uint8_t pin_;
  bool activeLow_;
};

// The status LED on a common-anode or common-cathode RGB LED with one PWM pin per color, like
// the onboard LED of Particle boards: StatusRgbLed(RGBR, RGBG, RGBB, Polarity::ActiveLow).
class StatusRgbLed : public StatusDisplay {
 public:
  StatusRgbLed(uint8_t red, uint8_t green, uint8_t blue, Polarity polarity = Polarity::ActiveHigh)
      : pins_{red, green, blue}, activeLow_(polarity == Polarity::ActiveLow) {}

  void begin() override;
  void show(uint8_t r, uint8_t g, uint8_t b) override;

 private:
  uint8_t pins_[3];
  bool activeLow_;
};

// A NeoPixel strip as the pixels of a LedStrip.
class NeoPixelStrip : public PixelOutput {
 public:
  NeoPixelStrip(int16_t pin, uint16_t count, neoPixelType type = NEO_GRB + NEO_KHZ800)
      : own_(count, pin, type), strip_(own_) {}
  // A strip the sketch also drives.
  explicit NeoPixelStrip(Adafruit_NeoPixel& strip) : strip_(strip) {}

  uint16_t count() const override { return strip_.numPixels(); }
  void setPixel(uint16_t index, uint32_t rgb) override {
    if (!begun_) {
      strip_.begin();
      begun_ = true;
    }
    strip_.setPixelColor(index, rgb);
  }
  void show() override { strip_.show(); }

 private:
  Adafruit_NeoPixel own_;
  Adafruit_NeoPixel& strip_;
  bool begun_ = false;
};

}  // namespace atom

#endif  // ATOM_STATUS_DISPLAYS_H
