// AtomUITFT.h — a Screen on any TFT that TFT_eSPI drives (ILI9341, ST7789, ST7735, ILI9488, ...).
// Include it from the sketch, which also lists bodmer/TFT_eSPI and sets its pins in build flags.
//
//   TFT_eSPI tft;
//   TftDisplay display(tft, 1);  // rotation 1: landscape
//   Screen screen(display);
//
// For touch, pass a function that reads the panel's touch controller in screen pixels, or use
// AtomUICYD.h on the Cheap Yellow Display, which wires its XPT2046 for you.

#ifndef ATOM_UI_TFT_H
#define ATOM_UI_TFT_H

#include <Arduino.h>
#include <TFT_eSPI.h>

#include <functional>

#include "AtomUI.h"

namespace atom {
namespace ui {

class TftDisplay : public Display {
 public:
  using TouchReader = std::function<bool(int16_t& x, int16_t& y)>;

  TftDisplay(TFT_eSPI& tft, uint8_t rotation = 1, TouchReader touch = nullptr)
      : tft_(tft), rotation_(rotation), touch_(std::move(touch)) {}

  DisplayInfo info() const override {
    DisplayInfo i;
    i.width = (rotation_ & 1) ? TFT_HEIGHT : TFT_WIDTH;
    i.height = (rotation_ & 1) ? TFT_WIDTH : TFT_HEIGHT;
    i.depth = 16;
    i.touch = static_cast<bool>(touch_);
    i.kind = "tft";
    return i;
  }

  void begin() override {
    tft_.init();
    tft_.setRotation(rotation_);
    // Screen hands over native RGB565 words; the panel wants them high byte first.
    tft_.setSwapBytes(true);
    tft_.fillScreen(TFT_BLACK);
  }

  void write(int16_t x, int16_t y, uint16_t w, uint16_t h, const uint16_t* pixels) override {
    tft_.pushImage(x, y, w, h, const_cast<uint16_t*>(pixels));
  }

  bool readTouch(int16_t& x, int16_t& y) override { return touch_ && touch_(x, y); }

  void brightness(uint8_t level) override {
#if defined(TFT_BL) && TFT_BL >= 0
    analogWrite(TFT_BL, level);
#else
    (void)level;
#endif
  }

  void touch(TouchReader reader) { touch_ = std::move(reader); }
  TFT_eSPI& tft() { return tft_; }

 private:
  TFT_eSPI& tft_;
  uint8_t rotation_;
  TouchReader touch_;
};

}  // namespace ui
}  // namespace atom

using atom::ui::TftDisplay;

#endif  // ATOM_UI_TFT_H
