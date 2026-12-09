// AtomUICYD.h — the Cheap Yellow Display (ESP32-2432S028R): its 320x240 ILI9341 and XPT2046
// touchscreen, ready for a Screen. The sketch lists bodmer/TFT_eSPI and
// PaulStoffregen/XPT2046_Touchscreen and sets the TFT pins in build flags, as
// firmware/examples/esp32-cyd-screen/platformio.ini does.
//
//   CydDisplay display;
//   Screen screen(display);
//   device.add(screen);
//
// Touches are mapped with the calibration most boards share; pass your own to the constructor if
// taps land off target (read raw values with `display.raw()`).

#ifndef ATOM_UI_CYD_H
#define ATOM_UI_CYD_H

#include <SPI.h>
#include <XPT2046_Touchscreen.h>

#include "AtomUITFT.h"

namespace atom {
namespace ui {

struct TouchCalibration {
  int16_t xMin = 200;
  int16_t xMax = 3700;
  int16_t yMin = 240;
  int16_t yMax = 3800;
  int16_t minPressure = 200;
};

class CydDisplay : public TftDisplay {
 public:
  explicit CydDisplay(uint8_t rotation = 1, TouchCalibration cal = TouchCalibration())
      : TftDisplay(tft_, rotation), rotation_(rotation), cal_(cal), touchSpi_(VSPI),
        ts_(kTouchCs, kTouchIrq) {
    touch([this](int16_t& x, int16_t& y) { return readCalibrated(x, y); });
  }

  void begin() override {
    TftDisplay::begin();
    touchSpi_.begin(kTouchClk, kTouchMiso, kTouchMosi, kTouchCs);
    ts_.begin(touchSpi_);
    ts_.setRotation(rotation_);
  }

  // The last raw reading, for calibrating.
  TS_Point raw() { return ts_.getPoint(); }
  XPT2046_Touchscreen& touchscreen() { return ts_; }

 private:
  static constexpr uint8_t kTouchClk = 25;
  static constexpr uint8_t kTouchMiso = 39;
  static constexpr uint8_t kTouchMosi = 32;
  static constexpr uint8_t kTouchCs = 33;
  static constexpr uint8_t kTouchIrq = 36;

  bool readCalibrated(int16_t& x, int16_t& y) {
    if (!ts_.touched()) return false;
    const TS_Point p = ts_.getPoint();
    if (p.z < cal_.minPressure) return false;
    const DisplayInfo i = info();
    x = static_cast<int16_t>(constrain(map(p.x, cal_.xMin, cal_.xMax, 0, i.width - 1), 0, i.width - 1));
    y = static_cast<int16_t>(constrain(map(p.y, cal_.yMin, cal_.yMax, 0, i.height - 1), 0, i.height - 1));
    return true;
  }

  TFT_eSPI tft_;
  uint8_t rotation_;
  TouchCalibration cal_;
  SPIClass touchSpi_;
  XPT2046_Touchscreen ts_;
};

}  // namespace ui
}  // namespace atom

using atom::ui::CydDisplay;

#endif  // ATOM_UI_CYD_H
