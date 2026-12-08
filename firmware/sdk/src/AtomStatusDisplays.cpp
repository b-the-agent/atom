#include "AtomStatusDisplays.h"

#include <algorithm>

namespace atom {

StatusNeoPixel::StatusNeoPixel(int16_t pin, uint16_t index, uint16_t count, neoPixelType type)
    : own_(count, pin, type), strip_(own_), index_(index) {}

StatusNeoPixel::StatusNeoPixel(Adafruit_NeoPixel& strip, uint16_t index)
    : strip_(strip), index_(index) {}

void StatusNeoPixel::begin() { strip_.begin(); }

void StatusNeoPixel::show(uint8_t r, uint8_t g, uint8_t b) {
  strip_.setPixelColor(index_, r, g, b);
  strip_.show();
}

StatusMonoLed::StatusMonoLed(uint8_t pin, bool activeLow) : pin_(pin), activeLow_(activeLow) {}

void StatusMonoLed::begin() {
  pinMode(pin_, OUTPUT);
  show(0, 0, 0);
}

void StatusMonoLed::show(uint8_t r, uint8_t g, uint8_t b) {
  const uint8_t level = std::max(r, std::max(g, b));
  analogWrite(pin_, activeLow_ ? 255 - level : level);
}

void StatusRgbLed::begin() {
  for (uint8_t pin : pins_) pinMode(pin, OUTPUT);
  show(0, 0, 0);
}

void StatusRgbLed::show(uint8_t r, uint8_t g, uint8_t b) {
  const uint8_t levels[3] = {r, g, b};
  for (int i = 0; i < 3; ++i) analogWrite(pins_[i], activeLow_ ? 255 - levels[i] : levels[i]);
}

}  // namespace atom
