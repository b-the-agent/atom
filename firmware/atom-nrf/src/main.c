#include <zephyr/drivers/gpio.h>
#include <zephyr/drivers/hwinfo.h>
#include <zephyr/kernel.h>
#include <zephyr/logging/log.h>

#include "particle.h"

LOG_MODULE_REGISTER(atom, LOG_LEVEL_INF);

static const struct gpio_dt_spec status_blue = GPIO_DT_SPEC_GET(DT_ALIAS(led3), gpios);

int main(void)
{
	uint8_t id[8];
	ssize_t len = hwinfo_get_device_id(id, sizeof(id));

	gpio_pin_configure_dt(&status_blue, GPIO_OUTPUT_INACTIVE);

	for (uint32_t tick = 0;; tick++) {
		gpio_pin_toggle_dt(&status_blue);
		if (tick % 10 == 0) {
			LOG_INF("atom on %s, id %02x%02x%02x%02x%02x%02x%02x%02x (%d), up %u s",
				PARTICLE_PLATFORM_NAME, id[0], id[1], id[2], id[3], id[4], id[5],
				id[6], id[7], (int)len, k_uptime_seconds());
		}
		k_msleep(500);
	}
	return 0;
}
