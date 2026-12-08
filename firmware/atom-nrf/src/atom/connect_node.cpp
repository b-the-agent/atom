/*
 * Atom Connect node uplink, for boards whose only network is Thread (the
 * Xenon): find a gateway on the mesh and hand it our frames.
 */

#include <string>

#include <ArduinoJson.h>
#include <zephyr/drivers/hwinfo.h>
#include <zephyr/kernel.h>
#include <zephyr/logging/log.h>
#include <zephyr/net/socket.h>

#include "atom.h"
#include "connect.h"

LOG_MODULE_REGISTER(atom_node, LOG_LEVEL_INF);

namespace {

class NodeUplink : public atom::Uplink {
public:
	int fd = -1;
	struct k_mutex tx_lock;

	bool send(const std::string &frame) override
	{
		std::string line = frame + "\n";
		k_mutex_lock(&tx_lock, K_FOREVER);
		size_t off = 0;
		while (fd >= 0 && off < line.size()) {
			ssize_t n = zsock_send(fd, line.data() + off, line.size() - off, 0);
			if (n <= 0) {
				break;
			}
			off += n;
		}
		k_mutex_unlock(&tx_lock);
		return off == line.size();
	}

	const char *name() const override { return "Thread gateway"; }

	void restart() override
	{
		k_mutex_lock(&tx_lock, K_FOREVER);
		if (fd >= 0) {
			zsock_shutdown(fd, ZSOCK_SHUT_RDWR);
		}
		k_mutex_unlock(&tx_lock);
	}
};

NodeUplink uplink;
std::string node_id;

/* Asks the mesh for a gateway; returns its address in gw. */
bool discover(struct net_sockaddr_in6 &gw)
{
	int fd = zsock_socket(NET_AF_INET6, NET_SOCK_DGRAM, NET_IPPROTO_UDP);
	if (fd < 0) {
		return false;
	}
	struct net_sockaddr_in6 all = {};
	all.sin6_family = NET_AF_INET6;
	all.sin6_port = net_htons(ATOM_CONNECT_PORT);
	zsock_inet_pton(NET_AF_INET6, "ff03::1", &all.sin6_addr);

	static const char probe[] = "{\"type\":\"discover\"}";
	bool found = false;
	for (int attempt = 0; attempt < 3 && !found; attempt++) {
		zsock_sendto(fd, probe, sizeof(probe) - 1, 0, (struct net_sockaddr *)&all, sizeof(all));
		struct zsock_pollfd pfd = {fd, ZSOCK_POLLIN, 0};
		if (zsock_poll(&pfd, 1, 2000) <= 0) {
			continue;
		}
		char buf[64];
		net_socklen_t len = sizeof(gw);
		ssize_t n = zsock_recvfrom(fd, buf, sizeof(buf) - 1, 0, (struct net_sockaddr *)&gw, &len);
		if (n > 0) {
			buf[n] = '\0';
			found = strstr(buf, "\"gateway\"") != nullptr;
		}
	}
	zsock_close(fd);
	return found;
}

void run_once(const std::string &token)
{
	struct net_sockaddr_in6 gw;
	if (!discover(gw)) {
		LOG_INF("no gateway answered discovery");
		return;
	}
	char addr[NET_IPV6_ADDR_LEN];
	zsock_inet_ntop(NET_AF_INET6, &gw.sin6_addr, addr, sizeof(addr));

	int fd = zsock_socket(NET_AF_INET6, NET_SOCK_STREAM, NET_IPPROTO_TCP);
	gw.sin6_port = net_htons(ATOM_CONNECT_PORT);
	if (fd < 0 || zsock_connect(fd, (struct net_sockaddr *)&gw, sizeof(gw)) < 0) {
		LOG_WRN("cannot reach gateway %s (%d)", addr, errno);
		if (fd >= 0) {
			zsock_close(fd);
		}
		return;
	}
	LOG_INF("connected to gateway %s", addr);

	k_mutex_lock(&uplink.tx_lock, K_FOREVER);
	uplink.fd = fd;
	k_mutex_unlock(&uplink.tx_lock);

	{
		JsonDocument hello;
		hello["type"] = "node.hello";
		hello["node"] = node_id;
		hello["token"] = token;
		std::string out;
		serializeJson(hello, out);
		uplink.send(out);
	}

	bool up = false;
	std::string rx;
	char buf[256];
	for (;;) {
		struct zsock_pollfd pfd = {fd, ZSOCK_POLLIN, 0};
		int rc = zsock_poll(&pfd, 1, up ? 90000 : 15000);
		if (rc == 0 && !up) {
			LOG_WRN("gateway did not attach us");
			break;
		}
		if (rc <= 0) {
			break; /* pings every 25 s keep a live session busy */
		}
		ssize_t n = zsock_recv(fd, buf, sizeof(buf), 0);
		if (n <= 0) {
			break;
		}
		rx.append(buf, n);
		size_t nl;
		while ((nl = rx.find('\n')) != std::string::npos) {
			std::string line = rx.substr(0, nl);
			rx.erase(0, nl + 1);
			if (up && line.find("\"type\":\"connected\"") != std::string::npos) {
				/* The gateway re-attached us on a new uplink: a new
				 * server session, so say hello again. */
				atom::uplink_up(&uplink);
				continue;
			}
			if (!up) {
				if (line.find("\"connected\"") == std::string::npos) {
					continue;
				}
				up = true;
				atom::uplink_up(&uplink);
				continue;
			}
			atom::uplink_frame(line);
		}
		if (rx.size() > ATOM_CONNECT_MAX_LINE) {
			break;
		}
	}

	if (up) {
		atom::uplink_down(&uplink);
	}
	k_mutex_lock(&uplink.tx_lock, K_FOREVER);
	uplink.fd = -1;
	k_mutex_unlock(&uplink.tx_lock);
	zsock_close(fd);
	LOG_INF("left gateway %s", addr);
}

void node_thread(void *, void *, void *)
{
	k_mutex_init(&uplink.tx_lock);

	uint8_t id[8] = {0};
	ssize_t len = hwinfo_get_device_id(id, sizeof(id));
	char hex[17] = {0};
	for (int i = 0; i < len && i < 8; i++) {
		snprintk(hex + 2 * i, 3, "%02x", id[i]);
	}
	node_id = hex;

	uint32_t backoff = 2;
	for (;;) {
		const auto &cfg = atom::config();
		if (cfg.token.empty()) {
			k_sleep(K_SECONDS(2));
			continue;
		}
		int64_t started = k_uptime_get();
		run_once(cfg.token);
		if (k_uptime_get() - started > 60000) {
			backoff = 2;
		}
		k_sleep(K_SECONDS(backoff));
		backoff = MIN(backoff * 2, 30U);
	}
}

K_THREAD_DEFINE(atom_node_thread, 6144, node_thread, nullptr, nullptr, nullptr,
		K_PRIO_PREEMPT(10), 0, 3000);

} // namespace
