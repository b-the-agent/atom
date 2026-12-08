// The default sketch, the same code as on an ESP32: a switch named "led" on
// the blue D7 LED. Build your own with
//   west build -b particle_argon firmware/atom-nrf -- -DATOM_SKETCH=/path/to/sketch.cpp
#include <Atom.h>

Atom device;
StatusRgbLed statusLed(RGBR, RGBG, RGBB, Polarity::ActiveLow);
DigitalOutput blueLed(LED_BUILTIN);
Switch led("led");

void setup() {
  led.bind(blueLed);  // variable led, function led: on, off, toggle
  device.add(led);
  device.begin(statusLed);
}

void loop() {
  device.loop();
}
