/*
 * The Adafruit_NeoPixel API on the nRF52840, so StatusNeoPixel and
 * NeoPixelStrip build unchanged. Pixels go out bit-banged against the
 * 64 MHz cycle counter with interrupts off, about 30 us per pixel.
 */
#pragma once

#include <Arduino.h>

typedef uint16_t neoPixelType;

/* Byte offsets packed as Adafruit does: W, R, G, B in two bits each. */
#define NEO_RGB ((0 << 6) | (0 << 4) | (1 << 2) | (2))
#define NEO_RBG ((0 << 6) | (0 << 4) | (2 << 2) | (1))
#define NEO_GRB ((1 << 6) | (1 << 4) | (0 << 2) | (2))
#define NEO_GBR ((2 << 6) | (2 << 4) | (0 << 2) | (1))
#define NEO_BRG ((1 << 6) | (1 << 4) | (2 << 2) | (0))
#define NEO_BGR ((2 << 6) | (2 << 4) | (1 << 2) | (0))
#define NEO_RGBW ((3 << 6) | (0 << 4) | (1 << 2) | (2))
#define NEO_GRBW ((3 << 6) | (1 << 4) | (0 << 2) | (2))
#define NEO_KHZ800 0x0000
#define NEO_KHZ400 0x0100

class Adafruit_NeoPixel {
public:
	Adafruit_NeoPixel(uint16_t n, int16_t pin = 6, neoPixelType type = NEO_GRB + NEO_KHZ800);
	Adafruit_NeoPixel() : Adafruit_NeoPixel(0, -1) {}
	~Adafruit_NeoPixel();

	void begin();
	void show();
	bool canShow() { return true; }
	void setPin(int16_t pin);
	void updateLength(uint16_t n);
	void updateType(neoPixelType type);
	void setPixelColor(uint16_t n, uint8_t r, uint8_t g, uint8_t b);
	void setPixelColor(uint16_t n, uint8_t r, uint8_t g, uint8_t b, uint8_t w);
	void setPixelColor(uint16_t n, uint32_t c);
	uint32_t getPixelColor(uint16_t n) const;
	void fill(uint32_t c = 0, uint16_t first = 0, uint16_t count = 0);
	void clear();
	void setBrightness(uint8_t b) { brightness_ = b; }
	uint8_t getBrightness() const { return brightness_; }
	uint16_t numPixels() const { return count_; }
	int16_t getPin() const { return pin_; }
	uint8_t *getPixels() const { return pixels_; }

	static uint32_t Color(uint8_t r, uint8_t g, uint8_t b)
	{
		return ((uint32_t)r << 16) | ((uint32_t)g << 8) | b;
	}
	static uint32_t Color(uint8_t r, uint8_t g, uint8_t b, uint8_t w)
	{
		return ((uint32_t)w << 24) | Color(r, g, b);
	}

private:
	uint8_t bytesPerPixel() const { return wOffset_ == rOffset_ ? 3 : 4; }

	uint16_t count_ = 0;
	int16_t pin_ = -1;
	bool khz400_ = false;
	uint8_t rOffset_ = 1, gOffset_ = 0, bOffset_ = 2, wOffset_ = 1;
	uint8_t brightness_ = 0; /* 0 means full, as in Adafruit's library */
	uint8_t *pixels_ = nullptr;
};
