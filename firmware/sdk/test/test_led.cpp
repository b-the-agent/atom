#include "AtomLed.h"

#include <cassert>
#include <iostream>

using namespace atom;

namespace {

int testsPassed = 0;

void pass(const char* name) {
  ++testsPassed;
  std::cout << "  [PASS] " << name << "\n";
}

struct FakeDisplay : StatusDisplay {
  uint32_t color = 0xdeadbeef;
  int shows = 0;
  void show(uint8_t r, uint8_t g, uint8_t b) override {
    color = (static_cast<uint32_t>(r) << 16) | (static_cast<uint32_t>(g) << 8) | b;
    ++shows;
  }
};

FakeDisplay display;
uint32_t now = 0;
LEDService& led = LEDService::instance();

uint32_t at(uint32_t ms) {
  now = ms;
  led.update(now);
  return display.color;
}

uint32_t advance(uint32_t ms) { return at(now + ms); }

// Starts each test from a fresh pattern clock with no signals and full brightness.
void reset() {
  for (int i = 0; i < LED_SIGNAL_COUNT; ++i) led.stopSignal(static_cast<LEDSignal>(i));
  LEDSystemTheme::restoreDefault();
  RGB.control(false);
  RGB.brightness(255);
  now += 1000;
  LEDStatus idle(RGB_COLOR_BLACK, LED_PATTERN_INVALID, LED_PRIORITY_CRITICAL);
  idle.setActive(true);
  at(now);
}

void testUserStatusSharesTheLedByPriority() {
  reset();
  led.startSignal(LED_SIGNAL_CLOUD_CONNECTED);  // background
  LEDStatus normal(RGB_COLOR_RED);
  normal.setActive(true);
  assert(advance(20) == 0xff0000);

  led.stopSignal(LED_SIGNAL_CLOUD_CONNECTED);
  led.startSignal(LED_SIGNAL_CLOUD_CONNECTING);  // normal: the system wins the tie
  assert(advance(20) == 0x00ffff);

  LEDStatus important(RGB_COLOR_YELLOW, LED_PATTERN_SOLID, LED_PRIORITY_IMPORTANT);
  important.setActive(true);
  assert(advance(20) == 0xffff00);
  pass("user statuses beat background signals, tie normal signals, and beat them when important");
}

void testNewestStatusWinsAtEqualPriority() {
  reset();
  LEDStatus first(RGB_COLOR_RED);
  LEDStatus second(RGB_COLOR_GREEN);
  first.setActive(true);
  second.setActive(true);
  assert(advance(20) == 0x00ff00);
  first.setActive(true);  // reactivating makes it the newest
  assert(advance(20) == 0xff0000);
  first.setActive(false);
  assert(advance(20) == 0x00ff00);
  {
    LEDStatus scoped(RGB_COLOR_BLUE);
    scoped.setActive(true);
    assert(advance(20) == 0x0000ff);
  }
  assert(advance(20) == 0x00ff00);  // destroyed statuses leave the LED
  pass("newest status wins a tie; deactivated and destroyed statuses fall away");
}

void testBlinkAndFadeFollowParticleTiming() {
  reset();
  LEDStatus blink(RGB_COLOR_WHITE, LED_PATTERN_BLINK, LED_SPEED_SLOW);  // 500 ms period
  assert(blink.period() == 500);
  blink.setActive(true);
  const uint32_t start = now + 10;  // the pattern starts at the first redraw that shows it
  assert(at(start) == 0xffffff);
  assert(at(start + 240) == 0xffffff);
  assert(at(start + 260) == 0x000000);
  assert(at(start + 490) == 0x000000);
  assert(at(start + 510) == 0xffffff);
  blink.setActive(false);

  LEDStatus fade(0x00c8c8c8, LED_PATTERN_FADE, static_cast<uint16_t>(1000));
  fade.setActive(true);
  const uint32_t fadeStart = now + 10;
  assert(at(fadeStart) == 0xc8c8c8);        // starts bright
  assert(at(fadeStart + 250) == 0x646464);  // half way out
  assert(at(fadeStart + 500) == 0x000000);  // dark at mid-period
  assert(at(fadeStart + 750) == 0x646464);  // half way back
  pass("blink and breathing patterns use Particle's periods and phases");
}

void testBrightnessScalesEveryColor() {
  reset();
  assert(RGB.brightness() == 255);
  RGB.brightness(96);
  LEDStatus status(0x00ff8000);
  status.setActive(true);
  assert(advance(20) == 0x603000);
  pass("brightness scales the color sent to the display");
}

void testRgbControlOverridesAndOffDarkens() {
  reset();
  LEDStatus status(RGB_COLOR_GREEN, LED_PATTERN_SOLID, LED_PRIORITY_CRITICAL);
  status.setActive(true);
  RGB.control(true);
  RGB.color(1, 2, 3);
  assert(advance(20) == 0x010203);
  RGB.control(false);
  assert(advance(20) == 0x00ff00);
  status.off();
  assert(advance(20) == 0x000000);  // an active, off status still holds the LED dark
  pass("RGB.control overrides every status and off() darkens the LED");
}

void testThemeRecolorsSystemSignals() {
  reset();
  LEDSystemTheme theme;
  theme.setSignal(LED_SIGNAL_CLOUD_CONNECTED, RGB_COLOR_ORANGE);
  theme.apply();
  led.startSignal(LED_SIGNAL_CLOUD_CONNECTED);
  assert(advance(20) == 0xff6000);
  LEDSystemTheme::restoreDefault();
  LEDSystemTheme defaults;
  assert(defaults.color(LED_SIGNAL_CLOUD_CONNECTED) == RGB_COLOR_CYAN);
  assert(defaults.pattern(LED_SIGNAL_CLOUD_CONNECTED) == LED_PATTERN_FADE);
  assert(defaults.period(LED_SIGNAL_LISTENING_MODE) == 500);
  pass("LEDSystemTheme recolors signals and restoreDefault brings Particle's theme back");
}

void testDisplayOnlyRedrawsOnChange() {
  reset();
  LEDStatus status(RGB_COLOR_RED);
  status.setActive(true);
  advance(20);
  const int shows = display.shows;
  advance(20);
  advance(20);
  assert(display.shows == shows);
  status.setColor(RGB_COLOR_BLUE);
  advance(5);  // inside the 10 ms redraw interval
  assert(display.shows == shows);
  advance(5);
  assert(display.shows == shows + 1 && display.color == 0x0000ff);
  pass("the display redraws only when the color changes, at most every 10 ms");
}

void testWhenConnectedWaitsForTheCloud() {
  reset();
  led.startSignal(LED_SIGNAL_CLOUD_CONNECTING);
  LEDStatus light(Color::White, Pattern::Solid, Priority::Important);
  light.whenConnected();
  assert(light.isActive());
  assert(advance(20) == 0x00ffff);  // blinking cyan shows through, not the light

  led.stopSignal(LED_SIGNAL_CLOUD_CONNECTING);
  led.startSignal(LED_SIGNAL_CLOUD_CONNECTED);
  assert(advance(20) == 0xffffff);
  light.set(false);
  assert(advance(20) == 0);  // off while connected darkens the LED, as an active status does

  led.stopSignal(LED_SIGNAL_CLOUD_CONNECTED);
  led.startSignal(LED_SIGNAL_NETWORK_CONNECTING);
  assert(advance(20) == 0x00ff00);
  light.setActive(false);
  led.stopSignal(LED_SIGNAL_NETWORK_CONNECTING);
  pass("a whenConnected() status shows only while the cloud-connected signal is on");
}

void testChainedPatternKeepsItsSpeed() {
  LEDStatus status(Color::Red);
  status.pattern(Pattern::Blink).speed(Speed::Fast);
  assert(status.period() == 100);
  status.pattern(Pattern::Breathe);
  assert(status.period() == 100);
  LEDStatus solid(Color::Red);
  solid.pattern(Pattern::Blink);
  assert(solid.period() == 200);
  pass("pattern() keeps a speed already set and gives a solid status a normal period");
}

}  // namespace

int main() {
  std::cout << "AtomLed tests\n";
  led.begin(display);
  testUserStatusSharesTheLedByPriority();
  testNewestStatusWinsAtEqualPriority();
  testBlinkAndFadeFollowParticleTiming();
  testBrightnessScalesEveryColor();
  testRgbControlOverridesAndOffDarkens();
  testThemeRecolorsSystemSignals();
  testDisplayOnlyRedrawsOnChange();
  testWhenConnectedWaitsForTheCloud();
  testChainedPatternKeepsItsSpeed();
  std::cout << testsPassed << " passed\n";
  return 0;
}
