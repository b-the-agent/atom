# DeviceOS C++ Firmware Super SDK

A Particle-inspired C++ firmware SDK for **PlatformIO**, **ESP32**, and **Arduino** that connects microcontrollers to the **DIY DeviceOS** cloud over a single persistent WebSocket (`/api/v1/ws`).

## Features

- **Single umbrella header**: `#include <DeviceOS.h>`
- **Cloud Variables**: Bind `int*`, `float*`, `double*`, `bool*`, `String*`, or C++ lambdas via `device.variable(...)`, or push ad-hoc updates with `device.setVariable(...)`. Automatically synced on `device.hello` and periodic intervals.
- **Remote Functions**: Register `device.function("rgb", [](const String& arg) -> int { ... })` — declared in `device.hello` and invoked remotely in real time.
- **Global Event Bus**: `device.publish(name, data)` and `device.subscribe(prefix, cb)` with automatic resubscription after reconnects.
- **NVS Credential Persistence**: Stores `wifi_ssid`, `wifi_pass`, `server_url`, `device_token`, `fleet`, and `device_name` in ESP32 `Preferences` (with clean `#ifdef ESP32` fallback for other Arduino targets).
- **Wi-Fi Captive Setup Portal**: Launches `DeviceOS-Setup-XXXX` at `http://192.168.4.1` with Wi-Fi network scanning and credential form.
- **Built-in Serial CLI (115200 baud)**: `help`, `status`, `wifi scan`, `wifi set <ssid> <pass>`, `cloud set <url> <token>`, `portal`, `publish <name> <data>`, `reset`, `reboot`.

## Installation

### PlatformIO

```ini
lib_deps =
  file://../../sdk
```

### Arduino IDE

Copy or symlink `firmware/sdk/` into your Arduino `libraries/DeviceOS/` folder and install `ArduinoJson` (^7) and `WebSockets` (by Markus Sattler, ^2.6.1) from the Library Manager.

## Quick Start

```cpp
#include <Arduino.h>
#include <DeviceOS.h>

DeviceOS device;
int lightLevel = 0;

void setup() {
  Serial.begin(115200);

  device.variable("light", &lightLevel);
  device.function("ping_led", [](const String& arg) -> int {
    Serial.println("Remote call: " + arg);
    return 1;
  });
  device.subscribe("demo/", [](const DeviceOSEvent& ev) {
    Serial.printf("Event %s = %s\n", ev.name.c_str(), ev.data.c_str());
  });

  DeviceOSOptions opts;
  opts.firmwareVersion = "1.0.0";
  device.begin(opts);
}

void loop() {
  device.loop();
}
```
