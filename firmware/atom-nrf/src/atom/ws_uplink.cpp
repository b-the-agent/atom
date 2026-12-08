/*
 * Direct uplink: a WebSocket to the Atom server over whatever IP interface
 * routes there (Wi-Fi on the Argon). Reconnects with backoff.
 */

#include <string>

#include <zephyr/kernel.h>
#include <zephyr/logging/log.h>
#include <zephyr/net/net_if.h>
#include <zephyr/net/socket.h>
#include <zephyr/net/websocket.h>

#include "atom.h"

LOG_MODULE_REGISTER(atom_ws, LOG_LEVEL_INF);

namespace {

class WsUplink : public atom::Uplink {
public:
	int ws = -1;
	struct k_mutex tx_lock;

	bool send(const std::string &frame) override
	{
		k_mutex_lock(&tx_lock, K_FOREVER);
		int rc = ws < 0 ? -ENOTCONN
				: websocket_send_msg(ws, (const uint8_t *)frame.data(), frame.size(),
						     WEBSOCKET_OPCODE_DATA_TEXT, true, true, 5000);
		k_mutex_unlock(&tx_lock);
		return rc >= 0;
	}

	const char *name() const override { return "websocket"; }
};

WsUplink uplink;
/* The library keeps tmp_buf as its raw receive buffer after the handshake,
 * so payloads must land somewhere else: sharing one buffer corrupts every
 * frame that arrives in the same TCP read as an earlier one. */
uint8_t ws_buf[2048];
uint8_t rx_buf[2048];

int open_tcp(const deviceos::ParsedServerURL &url)
{
	struct zsock_addrinfo hints = {};
	struct zsock_addrinfo *res = nullptr;
	char port[8];

	hints.ai_socktype = NET_SOCK_STREAM;
	snprintk(port, sizeof(port), "%u", url.port);
	int err = zsock_getaddrinfo(url.host.c_str(), port, &hints, &res);
	if (err) {
		LOG_WRN("cannot resolve %s (%d)", url.host.c_str(), err);
		return -EHOSTUNREACH;
	}

	int sock = -1;
	for (auto *ai = res; ai; ai = ai->ai_next) {
		sock = zsock_socket(ai->ai_family, ai->ai_socktype, ai->ai_protocol);
		if (sock < 0) {
			continue;
		}
		if (zsock_connect(sock, ai->ai_addr, ai->ai_addrlen) == 0) {
			break;
		}
		zsock_close(sock);
		sock = -1;
	}
	zsock_freeaddrinfo(res);
	return sock;
}

/* One connection, start to finish. Returns when it drops. */
void run_once(const std::string &server, const std::string &token)
{
	auto url = deviceos::parseServerUrl(server, token);
	if (!url.valid) {
		LOG_ERR("bad server URL: %s", url.error.c_str());
		k_sleep(K_SECONDS(30));
		return;
	}
	if (url.ssl) {
		LOG_ERR("wss:// needs TLS, which this build does not have yet; use ws:// or http://");
		k_sleep(K_SECONDS(30));
		return;
	}

	int sock = open_tcp(url);
	if (sock < 0) {
		return;
	}

	std::string host = url.host + ":" + std::to_string(url.port);
	struct websocket_request req = {};
	req.host = host.c_str();
	req.url = url.wsPath.c_str();
	req.tmp_buf = ws_buf;
	req.tmp_buf_len = sizeof(ws_buf);

	int ws = websocket_connect(sock, &req, 5000, nullptr);
	if (ws < 0) {
		LOG_WRN("WebSocket handshake with %s failed (%d)", host.c_str(), ws);
		zsock_close(sock);
		return;
	}

	k_mutex_lock(&uplink.tx_lock, K_FOREVER);
	uplink.ws = ws;
	k_mutex_unlock(&uplink.tx_lock);
	atom::uplink_up(&uplink);

	std::string message;
	for (;;) {
		uint32_t type = 0;
		uint64_t remaining = 0;
		int n = websocket_recv_msg(ws, rx_buf, sizeof(rx_buf), &type, &remaining, 60000);
		if (n == -EAGAIN) {
			continue;
		}
		if (n < 0 || (type & WEBSOCKET_FLAG_CLOSE)) {
			LOG_WRN("WebSocket closed (%d)", n);
			break;
		}
		if (!(type & WEBSOCKET_FLAG_TEXT) && message.empty()) {
			continue; /* pings and binary frames */
		}
		message.append((const char *)rx_buf, n);
		if (remaining == 0 && (type & WEBSOCKET_FLAG_FINAL)) {
			atom::uplink_frame(message);
			message.clear();
		}
	}

	atom::uplink_down(&uplink);
	k_mutex_lock(&uplink.tx_lock, K_FOREVER);
	uplink.ws = -1;
	k_mutex_unlock(&uplink.tx_lock);
	websocket_disconnect(ws);
}

void has_ipv4(struct net_if *iface, void *user_data)
{
	if (net_if_ipv4_get_global_addr(iface, NET_ADDR_PREFERRED)) {
		*static_cast<bool *>(user_data) = true;
	}
}

/* Backoff is for a server that refuses us, not for DHCP still running. */
void wait_for_ipv4()
{
	for (;;) {
		bool up = false;
		net_if_foreach(has_ipv4, &up);
		if (up) {
			return;
		}
		k_msleep(250);
	}
}

void ws_thread(void *, void *, void *)
{
	k_mutex_init(&uplink.tx_lock);
	uint32_t backoff = 2;

	for (;;) {
		const auto &cfg = atom::config();
		if (cfg.url.empty() || cfg.token.empty()) {
			k_sleep(K_SECONDS(2));
			continue;
		}
		wait_for_ipv4();
		int64_t started = k_uptime_get();
		run_once(cfg.url, cfg.token);
		if (k_uptime_get() - started > 60000) {
			backoff = 2;
		}
		k_sleep(K_SECONDS(backoff));
		backoff = MIN(backoff * 2, 60U);
	}
}

K_THREAD_DEFINE(atom_ws_thread, 6144, ws_thread, nullptr, nullptr, nullptr, K_PRIO_PREEMPT(10), 0,
		1000);

} // namespace
