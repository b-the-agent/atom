// AtomUIGFX.h — a Screen on anything with an Adafruit GFX driver: SSD1306 and SH1106 OLEDs,
// ST7735/ST7789 TFTs, NeoMatrix and Protomatter LED matrices, e-paper through GxEPD2. Include it
// from the sketch, which already includes the panel's library.
//
//   Adafruit_SSD1306 oled(128, 64, &Wire);
//   GfxDisplay<Adafruit_SSD1306> display(oled, {128, 64, 1, false, true, "oled"},
//                                        [] { oled.display(); });
//
//   Adafruit_NeoMatrix matrix(32, 8, PIN, ...);
//   GfxDisplay<Adafruit_NeoMatrix> display(matrix, {32, 8, 16, false, false, "matrix"},
//                                          [] { matrix.show(); });
//
// Monochrome panels (depth 1) get each pixel as on or off; color panels get RGB565. Panels without
// a GFX driver can use PixelDisplay with a function that sets one pixel.

#ifndef ATOM_UI_GFX_H
#define ATOM_UI_GFX_H

#include <functional>

#include "AtomUI.h"

namespace atom {
namespace ui {

template <typename Panel>
class GfxDisplay : public Display {
 public:
  GfxDisplay(Panel& panel, DisplayInfo info, std::function<void()> flush = nullptr,
             std::function<void()> begin = nullptr)
      : panel_(panel), info_(info), flush_(std::move(flush)), begin_(std::move(begin)) {}

  DisplayInfo info() const override { return info_; }
  void begin() override {
    if (begin_) begin_();
  }

  void write(int16_t x, int16_t y, uint16_t w, uint16_t h, const uint16_t* pixels) override {
    if (info_.depth == 1) {
      for (uint16_t r = 0; r < h; ++r) {
        for (uint16_t c = 0; c < w; ++c) {
          const uint16_t v = pixels[r * w + c];
          const uint32_t luma = ((v >> 11) & 0x1f) * 8 * 299 + ((v >> 5) & 0x3f) * 4 * 587 +
                                (v & 0x1f) * 8 * 114;
          panel_.drawPixel(x + c, y + r, luma >= 128000 ? 1 : 0);
        }
      }
      return;
    }
    panel_.drawRGBBitmap(x, y, pixels, w, h);
  }

  void flush() override {
    if (flush_) flush_();
  }

  // Touch from whatever controller the panel has, in screen pixels.
  void touch(std::function<bool(int16_t&, int16_t&)> reader) {
    touch_ = std::move(reader);
    info_.touch = static_cast<bool>(touch_);
  }
  bool readTouch(int16_t& x, int16_t& y) override { return touch_ && touch_(x, y); }

 private:
  Panel& panel_;
  DisplayInfo info_;
  std::function<void()> flush_;
  std::function<void()> begin_;
  std::function<bool(int16_t&, int16_t&)> touch_;
};

// Any panel, through a function that sets one pixel (RGB565, or 0 / 1 on a monochrome panel).
class PixelDisplay : public Display {
 public:
  using SetPixel = std::function<void(int16_t x, int16_t y, uint16_t color)>;

  PixelDisplay(DisplayInfo info, SetPixel set, std::function<void()> flush = nullptr)
      : info_(info), set_(std::move(set)), flush_(std::move(flush)) {}

  DisplayInfo info() const override { return info_; }
  void write(int16_t x, int16_t y, uint16_t w, uint16_t h, const uint16_t* pixels) override {
    for (uint16_t r = 0; r < h; ++r) {
      for (uint16_t c = 0; c < w; ++c) {
        uint16_t v = pixels[r * w + c];
        if (info_.depth == 1) {
          const uint32_t luma = ((v >> 11) & 0x1f) * 8 * 299 + ((v >> 5) & 0x3f) * 4 * 587 +
                                (v & 0x1f) * 8 * 114;
          v = luma >= 128000 ? 1 : 0;
        }
        set_(x + c, y + r, v);
      }
    }
  }
  void flush() override {
    if (flush_) flush_();
  }

 private:
  DisplayInfo info_;
  SetPixel set_;
  std::function<void()> flush_;
};

}  // namespace ui
}  // namespace atom

using atom::ui::GfxDisplay;
using atom::ui::PixelDisplay;

#endif  // ATOM_UI_GFX_H
