// AtomLed.h — the status LED, ported from Particle Device OS's LED signaling API (RGB,
// LEDStatus, LEDSystemTheme). The sketch supplies the hardware as a StatusDisplay when it calls
// device.begin(); the system and the sketch then share it by priority.
//
// Uses only std types so it can be host-tested; the Arduino displays live in
// AtomStatusDisplays.h.

#ifndef ATOM_LED_H
#define ATOM_LED_H

#include <cstdint>
#include <functional>
#include <vector>

// The ESP8266 is cooperative: its LED timer runs only while the sketch yields, so it needs no lock.
#if defined(__ZEPHYR__)
// Zephyr's libstdc++ has no std::recursive_mutex; its k_mutex is already recursive.
#include <zephyr/kernel.h>

#include <mutex>
#define ATOM_LED_LOCKED 1
namespace atom {
class LedMutex {
 public:
  LedMutex() { k_mutex_init(&m_); }
  void lock() { k_mutex_lock(&m_, K_FOREVER); }
  void unlock() { k_mutex_unlock(&m_); }

 private:
  k_mutex m_;
};
}  // namespace atom
#elif !defined(ESP8266)
#include <mutex>
#define ATOM_LED_LOCKED 1
namespace atom {
using LedMutex = std::recursive_mutex;
}  // namespace atom
#endif

#define RGB_COLOR_BLUE 0x000000ffu
#define RGB_COLOR_GREEN 0x0000ff00u
#define RGB_COLOR_CYAN 0x0000ffffu
#define RGB_COLOR_RED 0x00ff0000u
#define RGB_COLOR_MAGENTA 0x00ff00ffu
#define RGB_COLOR_YELLOW 0x00ffff00u
#define RGB_COLOR_WHITE 0x00ffffffu
#define RGB_COLOR_GRAY 0x001f1f1fu
#define RGB_COLOR_ORANGE 0x00ff6000u
#define RGB_COLOR_BLACK 0x00000000u

enum LEDPattern {
  LED_PATTERN_INVALID = 0,
  LED_PATTERN_SOLID = 1,
  LED_PATTERN_BLINK = 2,
  LED_PATTERN_FADE = 3,  // breathing
  LED_PATTERN_CUSTOM = 15
};

enum LEDSpeed { LED_SPEED_SLOW = 10, LED_SPEED_NORMAL = 20, LED_SPEED_FAST = 30 };

enum LEDPriority {
  LED_PRIORITY_BACKGROUND = 1,
  LED_PRIORITY_NORMAL = 2,
  LED_PRIORITY_IMPORTANT = 3,
  LED_PRIORITY_CRITICAL = 4
};

// The states Atom signals on its own, with Particle's default colors.
enum LEDSignal {
  LED_SIGNAL_NETWORK_OFF,         // no Wi-Fi credentials: breathing white
  LED_SIGNAL_NETWORK_CONNECTING,  // joining Wi-Fi: blinking green
  LED_SIGNAL_NETWORK_CONNECTED,   // on Wi-Fi, no cloud configured: breathing green
  LED_SIGNAL_CLOUD_CONNECTING,    // connecting to Atom: blinking cyan
  LED_SIGNAL_CLOUD_CONNECTED,     // connected to Atom: breathing cyan
  LED_SIGNAL_LISTENING_MODE,      // setup portal open: slow blinking blue
  LED_SIGNAL_FIRMWARE_UPDATE,     // OTA in progress: fast blinking magenta
  LED_SIGNAL_COUNT
};

namespace atom {

// Readable names for the constants above: LEDStatus light(Color::White, Pattern::Solid).
namespace Color {
constexpr uint32_t rgb(uint8_t r, uint8_t g, uint8_t b) {
  return (static_cast<uint32_t>(r) << 16) | (static_cast<uint32_t>(g) << 8) | b;
}
constexpr uint32_t Black = RGB_COLOR_BLACK;
constexpr uint32_t White = RGB_COLOR_WHITE;
constexpr uint32_t Gray = RGB_COLOR_GRAY;
constexpr uint32_t Red = RGB_COLOR_RED;
constexpr uint32_t Orange = RGB_COLOR_ORANGE;
constexpr uint32_t Yellow = RGB_COLOR_YELLOW;
constexpr uint32_t Green = RGB_COLOR_GREEN;
constexpr uint32_t Cyan = RGB_COLOR_CYAN;
constexpr uint32_t Blue = RGB_COLOR_BLUE;
constexpr uint32_t Magenta = RGB_COLOR_MAGENTA;
constexpr uint32_t WarmWhite = 0x00ffb46bu;
}  // namespace Color

namespace Pattern {
constexpr LEDPattern Solid = LED_PATTERN_SOLID;
constexpr LEDPattern Blink = LED_PATTERN_BLINK;
constexpr LEDPattern Breathe = LED_PATTERN_FADE;
constexpr LEDPattern Fade = LED_PATTERN_FADE;
constexpr LEDPattern Custom = LED_PATTERN_CUSTOM;
}  // namespace Pattern

namespace Speed {
constexpr LEDSpeed Slow = LED_SPEED_SLOW;
constexpr LEDSpeed Normal = LED_SPEED_NORMAL;
constexpr LEDSpeed Fast = LED_SPEED_FAST;
}  // namespace Speed

namespace Priority {
constexpr LEDPriority Background = LED_PRIORITY_BACKGROUND;
constexpr LEDPriority Normal = LED_PRIORITY_NORMAL;
constexpr LEDPriority Important = LED_PRIORITY_IMPORTANT;
constexpr LEDPriority Critical = LED_PRIORITY_CRITICAL;
}  // namespace Priority

// The hardware behind the status LED. show() receives the final color, after the pattern and
// RGB.brightness() are applied; a single-color display shows the brightest channel.
class StatusDisplay {
 public:
  virtual ~StatusDisplay() = default;
  virtual void begin() {}
  virtual void show(uint8_t r, uint8_t g, uint8_t b) = 0;
  // Whether show() may run on the LED system thread while the sketch runs. Return false when the
  // sketch also drives the same hardware; the LED then animates only from device.loop().
  virtual bool threadSafe() const { return true; }
};

uint16_t ledPatternPeriod(LEDPattern pattern, LEDSpeed speed);

// One indication the sketch (or the system) wants on the LED. Among active statuses the highest
// priority wins; at equal priority the system wins, then the most recently activated.
class LEDStatus {
 public:
  explicit LEDStatus(
      uint32_t color = RGB_COLOR_WHITE,
      LEDPattern pattern = LED_PATTERN_SOLID,
      LEDPriority priority = LED_PRIORITY_NORMAL);
  LEDStatus(
      uint32_t color,
      LEDPattern pattern,
      LEDSpeed speed,
      LEDPriority priority = LED_PRIORITY_NORMAL);
  LEDStatus(
      uint32_t color,
      LEDPattern pattern,
      uint16_t period,
      LEDPriority priority = LED_PRIORITY_NORMAL);
  explicit LEDStatus(LEDPattern pattern, LEDPriority priority = LED_PRIORITY_NORMAL);
  virtual ~LEDStatus();

  LEDStatus(const LEDStatus&) = delete;
  LEDStatus& operator=(const LEDStatus&) = delete;

  void setColor(uint32_t color) { color_ = color; }
  uint32_t color() const { return color_; }
  void setPattern(LEDPattern pattern) { pattern_ = pattern; }
  LEDPattern pattern() const { return pattern_; }
  void setSpeed(LEDSpeed speed) { period_ = ledPatternPeriod(pattern_, speed); }
  void setPeriod(uint16_t period) { period_ = period; }
  uint16_t period() const { return period_; }
  // Takes effect at the next setActive(true), as in Particle.
  void setPriority(LEDPriority priority) { priority_ = priority; }
  LEDPriority priority() const { return priority_; }

  // Chainable forms of the setters: status.color(Color::Red).pattern(Pattern::Blink). Set the
  // pattern before the speed, since a speed's period depends on the pattern.
  LEDStatus& color(uint32_t color) {
    color_ = color;
    return *this;
  }
  // Keeps the current period, or takes the pattern's normal one when there is none (solid).
  LEDStatus& pattern(LEDPattern pattern) {
    pattern_ = pattern;
    if (period_ == 0) period_ = ledPatternPeriod(pattern, LED_SPEED_NORMAL);
    return *this;
  }
  LEDStatus& speed(LEDSpeed speed) {
    setSpeed(speed);
    return *this;
  }
  LEDStatus& period(uint16_t period) {
    period_ = period;
    return *this;
  }
  LEDStatus& priority(LEDPriority priority) {
    priority_ = priority;
    return *this;
  }

  void on() { off_ = false; }
  void off() { off_ = true; }
  void set(bool on) { off_ = !on; }
  void toggle() { off_ = !off_; }
  bool isOn() const { return !off_; }
  bool isOff() const { return off_; }

  void setActive(bool active = true);
  void activate() { setActive(true); }
  void deactivate() { setActive(false); }
  bool isActive() const { return active_; }

  // Shows this status only while connected to Atom; otherwise the connection signal shows through.
  // Activates the status, so it needs no setActive() of its own.
  LEDStatus& whenConnected(bool only = true);
  bool showsOnlyWhenConnected() const { return whenConnected_; }

 protected:
  // LED_PATTERN_CUSTOM: called with the milliseconds since the previous update while this status
  // is shown; call setColor() from it.
  virtual void update(uint32_t ticks) { (void)ticks; }

 private:
  friend class LEDService;

  uint32_t color_;
  LEDPattern pattern_;
  uint16_t period_;
  LEDPriority priority_;
  bool off_ = false;
  bool active_ = false;
  bool system_ = false;
  bool whenConnected_ = false;
};

// Customizes how the system signals look. apply() lasts until reboot; it is not saved.
class LEDSystemTheme {
 public:
  LEDSystemTheme();  // starts from the current theme

  void setColor(LEDSignal signal, uint32_t color);
  uint32_t color(LEDSignal signal) const;
  void setPattern(LEDSignal signal, LEDPattern pattern);
  LEDPattern pattern(LEDSignal signal) const;
  void setSpeed(LEDSignal signal, LEDSpeed speed);
  void setPeriod(LEDSignal signal, uint16_t period);
  uint16_t period(LEDSignal signal) const;
  void setSignal(
      LEDSignal signal,
      uint32_t color,
      LEDPattern pattern = LED_PATTERN_SOLID,
      LEDSpeed speed = LED_SPEED_NORMAL);
  void setSignal(LEDSignal signal, uint32_t color, LEDPattern pattern, uint16_t period);

  void apply() const;
  static void restoreDefault();

  struct Signal {
    uint32_t color;
    LEDPattern pattern;
    uint16_t period;
  };

 private:
  Signal signals_[LED_SIGNAL_COUNT];
};

// Direct control of the LED, as Particle's RGB object. While controlled, RGB.color() is shown
// and every LEDStatus, the system's included, is hidden.
class RGBClass {
 public:
  void control(bool enable);
  bool controlled() const;
  void color(uint8_t r, uint8_t g, uint8_t b);
  void color(uint32_t rgb);
  void brightness(uint8_t value, bool update = true);
  uint8_t brightness() const;
  // Called with the color sent to the display each time it changes.
  void onChange(std::function<void(uint8_t r, uint8_t g, uint8_t b)> handler);
};

extern RGBClass RGB;

// Runs the LED: arbitrates statuses, animates patterns and drives the StatusDisplay.
// AtomClient owns the calls; sketches use RGB, LEDStatus and LEDSystemTheme. update() may run
// on the LED system thread, so every method that touches the status list takes the lock.
class LEDService {
 public:
  static LEDService& instance();

  void begin(StatusDisplay& display);
  void update(uint32_t nowMs);
  void startSignal(LEDSignal signal);
  void stopSignal(LEDSignal signal);
  bool signalStarted(LEDSignal signal) const;

 private:
  friend class LEDStatus;
  friend class LEDSystemTheme;
  friend class RGBClass;

  LEDService();
  LEDStatus* top() const;
  void activate(LEDStatus* status);
  void deactivate(LEDStatus* status);
  void setTheme(const LEDSystemTheme::Signal* signals);
  void getTheme(LEDSystemTheme::Signal* signals) const;

#ifdef ATOM_LED_LOCKED
  // Recursive so an onChange handler or custom pattern may call back into the LED API.
  mutable LedMutex mutex_;
#endif
  StatusDisplay* display_ = nullptr;
  std::vector<LEDStatus*> active_;  // highest priority first
  LEDStatus signals_[LED_SIGNAL_COUNT];

  bool controlled_ = false;
  uint32_t rgbColor_ = 0;
  uint8_t brightness_ = 96;  // Particle's default
  std::function<void(uint8_t, uint8_t, uint8_t)> onChange_;

  LEDPattern shownPattern_ = LED_PATTERN_INVALID;
  uint16_t shownPeriod_ = 0;
  uint32_t ticks_ = 0;
  uint32_t lastUpdateMs_ = 0;
  bool updated_ = false;
  uint32_t lastShown_ = 0;
  bool shown_ = false;
};

}  // namespace atom

#endif  // ATOM_LED_H
