#include <Adafruit_NeoPixel.h>

#include <stdlib.h>
#include <string.h>

#include <hal/nrf_gpio.h>
#include <zephyr/irq.h>
#include <zephyr/sys/util.h>

#include <cmsis_core.h>

Adafruit_NeoPixel::Adafruit_NeoPixel(uint16_t n, int16_t pin, neoPixelType type) : pin_(pin)
{
	updateType(type);
	updateLength(n);
}

Adafruit_NeoPixel::~Adafruit_NeoPixel()
{
	free(pixels_);
}

void Adafruit_NeoPixel::begin()
{
	if (pin_ < 0) {
		return;
	}
	pinMode(pin_, OUTPUT);
	digitalWrite(pin_, LOW);
	CoreDebug->DEMCR |= CoreDebug_DEMCR_TRCENA_Msk;
	DWT->CTRL |= DWT_CTRL_CYCCNTENA_Msk;
}

void Adafruit_NeoPixel::setPin(int16_t pin)
{
	pin_ = pin;
	begin();
}

void Adafruit_NeoPixel::updateLength(uint16_t n)
{
	free(pixels_);
	pixels_ = static_cast<uint8_t *>(calloc(n, bytesPerPixel()));
	count_ = pixels_ ? n : 0;
}

void Adafruit_NeoPixel::updateType(neoPixelType type)
{
	const bool hadWhite = pixels_ && bytesPerPixel() == 4;
	wOffset_ = (type >> 6) & 3;
	rOffset_ = (type >> 4) & 3;
	gOffset_ = (type >> 2) & 3;
	bOffset_ = type & 3;
	khz400_ = type & NEO_KHZ400;
	if (pixels_ && hadWhite != (bytesPerPixel() == 4)) {
		updateLength(count_);
	}
}

void Adafruit_NeoPixel::setPixelColor(uint16_t n, uint8_t r, uint8_t g, uint8_t b)
{
	setPixelColor(n, r, g, b, 0);
}

void Adafruit_NeoPixel::setPixelColor(uint16_t n, uint8_t r, uint8_t g, uint8_t b, uint8_t w)
{
	if (n >= count_) {
		return;
	}
	if (brightness_) {
		r = (r * brightness_) >> 8;
		g = (g * brightness_) >> 8;
		b = (b * brightness_) >> 8;
		w = (w * brightness_) >> 8;
	}
	uint8_t *p = &pixels_[n * bytesPerPixel()];
	p[rOffset_] = r;
	p[gOffset_] = g;
	p[bOffset_] = b;
	if (bytesPerPixel() == 4) {
		p[wOffset_] = w;
	}
}

void Adafruit_NeoPixel::setPixelColor(uint16_t n, uint32_t c)
{
	setPixelColor(n, c >> 16, c >> 8, c, c >> 24);
}

uint32_t Adafruit_NeoPixel::getPixelColor(uint16_t n) const
{
	if (n >= count_) {
		return 0;
	}
	const uint8_t *p = &pixels_[n * bytesPerPixel()];
	uint32_t c = Color(p[rOffset_], p[gOffset_], p[bOffset_]);
	if (bytesPerPixel() == 4) {
		c |= (uint32_t)p[wOffset_] << 24;
	}
	return c;
}

void Adafruit_NeoPixel::fill(uint32_t c, uint16_t first, uint16_t count)
{
	const uint16_t end = count == 0 || first + count > count_ ? count_ : first + count;
	for (uint16_t i = first; i < end; i++) {
		setPixelColor(i, c);
	}
}

void Adafruit_NeoPixel::clear()
{
	if (pixels_) {
		memset(pixels_, 0, count_ * bytesPerPixel());
	}
}

void Adafruit_NeoPixel::show()
{
	uint32_t pin = atomPinGpio(pin_);
	if (!pixels_ || pin == 0xFFFFFFFF) {
		return;
	}
	/* Decoding leaves the pin number within its port. */
	NRF_GPIO_Type *port = nrf_gpio_pin_port_decode(&pin);
	const uint32_t mask = 1u << pin;

	/* WS2812 timings in 64 MHz cycles: 1.25 us bits, 0.4 us/0.8 us highs. */
	const uint32_t hz = SystemCoreClock;
	const uint32_t period = khz400_ ? hz / 400000 : hz / 800000;
	const uint32_t t0h = khz400_ ? hz / 2000000 : hz / 2500000;
	const uint32_t t1h = khz400_ ? hz / 833333 : hz / 1250000;

	const size_t bytes = count_ * bytesPerPixel();
	const unsigned int key = irq_lock();
	uint32_t start = DWT->CYCCNT;
	for (size_t i = 0; i < bytes; i++) {
		const uint8_t byte = pixels_[i];
		for (uint8_t bit = 0x80; bit; bit >>= 1) {
			while (DWT->CYCCNT - start < period) {
			}
			start = DWT->CYCCNT;
			port->OUTSET = mask;
			const uint32_t high = (byte & bit) ? t1h : t0h;
			while (DWT->CYCCNT - start < high) {
			}
			port->OUTCLR = mask;
		}
	}
	while (DWT->CYCCNT - start < period) {
	}
	irq_unlock(key);
	/* Latch: hold low for at least 50 us before the next show(). */
	delayMicroseconds(60);
}
