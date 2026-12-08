/*
 * The part of the ESP32 core's WiFi API the Atom SDK uses, for its network
 * status, vitals and `wifi` commands. On the Argon it is the ESP32 Wi-Fi
 * link; on the Xenon, which has no Wi-Fi, it reports the Thread network the
 * board reaches Atom through (connected = attached, SSID = network name).
 */
#pragma once

#include <Arduino.h>

typedef enum {
	WL_IDLE_STATUS = 0,
	WL_NO_SSID_AVAIL = 1,
	WL_CONNECTED = 3,
	WL_CONNECT_FAILED = 4,
	WL_DISCONNECTED = 6,
} wl_status_t;

typedef enum { WIFI_OFF = 0, WIFI_STA = 1, WIFI_AP = 2, WIFI_AP_STA = 3 } wifi_mode_t;

class WiFiClass {
public:
	wl_status_t status();
	bool begin(const char *ssid, const char *passphrase = nullptr);
	bool disconnect(bool wifioff = false, bool eraseap = false);

	/* The SDK sets these the ESP32 way; Zephyr's drivers have no use for them. */
	bool mode(wifi_mode_t) { return true; }
	bool setSleep(bool) { return true; }
	bool setAutoReconnect(bool) { return true; }
	bool setHostname(const char *) { return true; }

	/* No setup portal here, so never an access point. */
	IPAddress softAPIP() { return IPAddress(); }
	IPAddress localIP();
	IPAddress gatewayIP();
	String macAddress();
	String SSID();
	int32_t RSSI();
	int32_t channel();

	/* Blocks for up to 10 s. */
	int16_t scanNetworks();
	String SSID(uint8_t i);
	int32_t RSSI(uint8_t i);
	void scanDelete();
};

extern WiFiClass WiFi;
