# Atom OS: shelved

We decided not to build our own Device OS. Atom's firmware stays Just A Library: add it to whatever board is lying around, through Arduino, PlatformIO, or Zephyr, and it works. This page explains why, and records the plan in case we come back to it.

## Why we said no

A full Particle-style OS gets one behavior on every board, but it costs a hardware port for every chip family. Each port needs clocks, interrupts, GPIO/SPI/I2C/ADC/PWM, flash, USB serial and DFU, radio, bootloader, and power management. That turns "a new board takes one more PlatformIO entry" into "a new board takes weeks", which is the opposite of the goal.

Particle Device OS itself isn't written from scratch. It's FreeRTOS, lwIP, mbedTLS, OpenThread, and Nordic's SDK, with a Particle hardware layer and system layer on top, maintained by a full-time team for about four chip families. Vendor code can't be avoided either: Espressif's Wi-Fi only ships as a binary blob in ESP-IDF, and nRF radios come from Nordic and OpenThread. We would also have to patch TLS, TCP/IP, and bootloader security issues ourselves, and we would lose the Arduino library ecosystem unless we built a Wiring compatibility layer. Particle's layer only partly works.

## What an OS would have bought us

- The same LED, threading, safe mode, OTA, and vitals on every board.
- Real safe mode: system firmware runs separately from the user app, so a sketch that crashes in a static constructor can't take the board down. Today, safe mode only skips the sketch's `setup()` and `loop()`.
- Small OTA updates that ship only the user app.
- A bootloader we own, with A/B slots, rollback, and signed images.
- One test matrix instead of one per framework.

## The plan, if we revisit it

Don't write a kernel. Build an Atom system layer on Zephyr and hide Zephyr:

1. Pull a portable core out of `firmware/sdk/src`: the client, protocol, LED state machine, system events, ledgers, and OTA logic, written against a small hardware interface (sockets and TLS, settings storage, OTA flash writes, clock, reset reason, LED tick thread, Wi-Fi setup). The platform `#if` branches in the SDK become backend functions.
2. Run Atom OS boards on Zephyr: nRF52840 (Argon, Xenon, Boron), ESP32 variants, RP2040/Pico W, and STM32. An `atom build --board <name>` command or a cloud compile hides west, devicetree, and Kconfig.
3. Get the Device OS features from existing parts: MCUboot for A/B OTA with rollback, and Zephyr's loadable extensions (LLEXT) to load the user app separately from system firmware.
4. Keep the Arduino library as a second backend on the same core, for boards Zephyr doesn't support (ESP8266) and for Arduino libraries.

Before you commit to this plan, settle three things. First, test whether Zephyr's ESP32 Wi-Fi holds up against ESP-IDF on real boards. Second, LLEXT is new, so try it in a spike first. Third, on the Argon, Particle's bootloader would have to chain to MCUboot or be replaced, and replacing it means Particle's Device Restore no longer works.

## Step 1 is worth doing on its own

Step 1 helps even without an OS. Today `firmware/sdk` (Arduino, ESP32/ESP8266) and `firmware/atom-nrf` (Zephyr, Argon/Xenon) share only `AtomProtocol.cpp`. The nRF build lacks most of the Particle-style API, has no TLS, and answers every OTA with "not supported". With a shared core, every board would get the same library.
