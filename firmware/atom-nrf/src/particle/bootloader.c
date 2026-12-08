/*
 * Hooks into the Particle bootloader: the DFU request it honors after a
 * reset, the 14400 baud "magic" that Particle tools use to ask for it, and
 * the watchdog it may leave running when it jumps to us.
 */

#include <zephyr/device.h>
#include <zephyr/drivers/uart.h>
#include <zephyr/kernel.h>
#include <zephyr/logging/log.h>
#include <zephyr/sys/reboot.h>
#include <hal/nrf_wdt.h>

#include "particle.h"

LOG_MODULE_REGISTER(particle, LOG_LEVEL_INF);

/* Device OS: ENTER_DFU_APP_REQUEST in BKP_DR1, the first backup register,
 * which lives at 0x2003f380 (platform_ram.ld). The bootloader reads it on
 * the next boot. */
#define ENTER_DFU_APP_REQUEST 0xEDFA
#define BACKUP_REGISTERS ((volatile uint32_t *)0x2003f380)

#define DFU_MAGIC_BAUD 14400

void particle_enter_dfu(void)
{
	LOG_WRN("rebooting into Particle DFU");
	k_msleep(50);
	(void)irq_lock();
	BACKUP_REGISTERS[0] = ENTER_DFU_APP_REQUEST;
	sys_reboot(SYS_REBOOT_COLD);
}

static void feed_bootloader_watchdog(void)
{
	if (!nrf_wdt_started_check(NRF_WDT)) {
		return;
	}
	for (int rr = 0; rr < 8; rr++) {
		if (nrf_wdt_reload_request_enable_check(NRF_WDT, rr)) {
			nrf_wdt_reload_request_set(NRF_WDT, rr);
		}
	}
}

static void particle_service(void *, void *, void *)
{
	const struct device *console = DEVICE_DT_GET_OR_NULL(DT_CHOSEN(zephyr_console));

	for (;;) {
		feed_bootloader_watchdog();

		uint32_t baud = 0;
		if (console && device_is_ready(console) &&
		    uart_line_ctrl_get(console, UART_LINE_CTRL_BAUD_RATE, &baud) == 0 &&
		    baud == DFU_MAGIC_BAUD) {
			particle_enter_dfu();
		}
		k_msleep(100);
	}
}

K_THREAD_DEFINE(particle_service_tid, 768, particle_service, NULL, NULL, NULL,
		K_HIGHEST_APPLICATION_THREAD_PRIO, 0, 0);
