/*
 * The part of links2004's WebSocketsClient that the Atom SDK uses, on top
 * of this board's uplinks (see src/atom/link.h). Uplink threads queue what
 * happens; loop() delivers it on the sketch's thread, as the Arduino
 * library does. The uplinks reconnect on their own after a drop.
 */
#pragma once

#include <Arduino.h>

#include <functional>

/* wss:// goes through the uplink's mbed TLS socket, as links2004 does with
 * its own TLS client when it defines this. */
#define HAS_SSL 1

enum WStype_t {
	WStype_ERROR,
	WStype_DISCONNECTED,
	WStype_CONNECTED,
	WStype_TEXT,
	WStype_BIN,
	WStype_FRAGMENT_TEXT_START,
	WStype_FRAGMENT_BIN_START,
	WStype_FRAGMENT,
	WStype_FRAGMENT_FIN,
	WStype_PING,
	WStype_PONG,
};

class WebSocketsClient {
public:
	using Handler = std::function<void(WStype_t type, uint8_t *payload, size_t length)>;

	void onEvent(Handler handler) { handler_ = std::move(handler); }
	void setReconnectInterval(unsigned long) {}
	void begin(const char *host, uint16_t port, const char *url = "/",
		   const char *protocol = "arduino");
	void beginSSL(const char *host, uint16_t port, const char *url = "/",
		      const char *fingerprint = "", const char *protocol = "arduino");
	void loop();
	void disconnect();
	bool sendTXT(const char *payload, size_t length = 0);
	bool isConnected();

private:
	void start(const char *host, uint16_t port, const char *url, bool tls);

	Handler handler_;
};
