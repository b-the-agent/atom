#include <Arduino.h>
#include <Atom.h>

// An ESP8266 that mirrors the CYD light switch on its built-in LED. Offline, the LED shows the
// connection status instead of the light.

Atom device("esp8266-switch-led");

// The ESP-12's built-in LED on GPIO2 is wired active-low. It is the status LED, and while
// connected the light's state takes it over.
StatusMonoLed statusLed(LED_BUILTIN, Polarity::ActiveLow);
LEDStatus lamp(Color::White, Pattern::Solid, Priority::Important);

// Variable `light`, and a `light` function that takes on, off, toggle or 40%.
Light light("light");

void setup() {
  lamp.whenConnected();
  // The switch publishes switch/state as {"state":"on","source":"touch"}.
  light.bind(lamp).follow("switch/state");

  device.add(light);
  // Each send on the ESP8266 waits a round trip, so report the light at most once a second.
  device.config().setupPortal(false).stateSyncInterval(1000);
  device.begin(statusLed);
}

void loop() {
  device.loop();
}
