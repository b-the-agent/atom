#include <zephyr/drivers/gpio.h>
#include <zephyr/drivers/hwinfo.h>
#include <zephyr/kernel.h>
#include <zephyr/logging/log.h>
#include <zephyr/settings/settings.h>
#include <zephyr/shell/shell.h>

#if defined(CONFIG_WIFI)
#include <zephyr/net/net_if.h>
#include <zephyr/net/dhcpv4.h>
#include <zephyr/net/net_mgmt.h>
#include <zephyr/net/wifi_mgmt.h>
#endif

#include "atom.h"

extern "C" {
#include "particle.h"
}

LOG_MODULE_REGISTER(atom, LOG_LEVEL_INF);

static const struct gpio_dt_spec user_led = GPIO_DT_SPEC_GET(DT_ALIAS(led0), gpios);
static const struct gpio_dt_spec status_red = GPIO_DT_SPEC_GET(DT_ALIAS(led1), gpios);
static const struct gpio_dt_spec status_green = GPIO_DT_SPEC_GET(DT_ALIAS(led2), gpios);
static const struct gpio_dt_spec status_blue = GPIO_DT_SPEC_GET(DT_ALIAS(led3), gpios);

#if defined(CONFIG_WIFI)
static struct net_mgmt_event_callback wifi_cb;
static struct net_mgmt_event_callback ipv4_cb;

static void on_wifi_event(struct net_mgmt_event_callback *cb, uint64_t event,
			  struct net_if *iface)
{
	const auto *status = static_cast<const struct wifi_status *>(cb->info);

	if (event == NET_EVENT_WIFI_CONNECT_RESULT) {
		if (status->status == 0) {
			LOG_INF("Wi-Fi joined, starting DHCP");
			net_dhcpv4_start(iface);
		} else {
			LOG_WRN("Wi-Fi join failed (%d)", status->status);
		}
	} else if (event == NET_EVENT_WIFI_DISCONNECT_RESULT) {
		net_dhcpv4_stop(iface);
	}
}

static void on_ipv4_event(struct net_mgmt_event_callback *cb, uint64_t event,
			  struct net_if *iface)
{
	char addr[NET_IPV4_ADDR_LEN];

	net_addr_ntop(NET_AF_INET, &iface->config.dhcpv4.requested_ip, addr, sizeof(addr));
	LOG_INF("Wi-Fi address %s", addr);
}

static void wifi_events_init()
{
	net_mgmt_init_event_callback(&wifi_cb, on_wifi_event,
				     NET_EVENT_WIFI_CONNECT_RESULT |
					     NET_EVENT_WIFI_DISCONNECT_RESULT);
	net_mgmt_add_event_callback(&wifi_cb);
	net_mgmt_init_event_callback(&ipv4_cb, on_ipv4_event, NET_EVENT_IPV4_DHCP_BOUND);
	net_mgmt_add_event_callback(&ipv4_cb);
}
#endif

static int cmd_atom_dfu(const struct shell *sh, size_t argc, char **argv)
{
	shell_print(sh, "rebooting into Particle DFU");
	particle_enter_dfu();
	return 0;
}

SHELL_SUBCMD_ADD((atom), dfu, NULL, "Reboot into the Particle bootloader's USB DFU mode",
		 cmd_atom_dfu, 0, 0);

static void set_status(bool r, bool g, bool b)
{
	gpio_pin_set_dt(&status_red, r);
	gpio_pin_set_dt(&status_green, g);
	gpio_pin_set_dt(&status_blue, b);
}

int main(void)
{
	uint8_t id[8] = {0};

	hwinfo_get_device_id(id, sizeof(id));
	LOG_INF("Atom %s on Particle %s, id %02x%02x%02x%02x%02x%02x%02x%02x",
		CONFIG_ATOM_FIRMWARE_VERSION, PARTICLE_PLATFORM_NAME, id[0], id[1], id[2], id[3],
		id[4], id[5], id[6], id[7]);

	settings_subsys_init();
	settings_load();

#if defined(CONFIG_WIFI)
	wifi_events_init();
#endif

	gpio_pin_configure_dt(&user_led, GPIO_OUTPUT_INACTIVE);
	gpio_pin_configure_dt(&status_red, GPIO_OUTPUT_INACTIVE);
	gpio_pin_configure_dt(&status_green, GPIO_OUTPUT_INACTIVE);
	gpio_pin_configure_dt(&status_blue, GPIO_OUTPUT_INACTIVE);

	/* Minute steps: a per-second value would send a frame every second,
	 * which adds up for every node relayed over Thread. */
	atom::variable("uptime", [] { return atom::Value((int64_t)k_uptime_seconds() / 60 * 60); });
	atom::set_variable("platform", PARTICLE_PLATFORM_NAME);
	/* Reading back an nRF output pin returns 0, so keep the state here. */
	static bool led_on;
	atom::variable("led", [] { return atom::Value(led_on); });
	atom::function("led", [](const std::string &arg) {
		led_on = arg == "on" || arg == "1" || arg == "true";
		gpio_pin_set_dt(&user_led, led_on);
		return int(led_on);
	});

	/* Particle-style status: blinking green while connecting, breathing
	 * cyan (here: slow cyan blink) once the cloud is connected. */
	for (uint32_t tick = 0;; tick++) {
		if (atom::connected()) {
			bool on = (tick / 10) % 2 == 0;
			set_status(false, on, on);
		} else {
			set_status(false, tick % 2 == 0, false);
		}
		k_msleep(100);
	}
	return 0;
}
