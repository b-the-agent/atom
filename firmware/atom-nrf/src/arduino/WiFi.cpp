#include <WiFi.h>

#include <string.h>

#include <zephyr/kernel.h>
#include <zephyr/net/net_if.h>

#if defined(CONFIG_WIFI)
#include <zephyr/net/net_mgmt.h>
#include <zephyr/net/wifi_credentials.h>
#include <zephyr/net/wifi_mgmt.h>
#else
#include <openthread.h>
#include <openthread/link.h>
#include <openthread/thread.h>
#endif

WiFiClass WiFi;

namespace {

String hex(const uint8_t *bytes, size_t len)
{
	char out[3 * 8];
	size_t n = 0;
	for (size_t i = 0; i < len && i < 8; i++) {
		n += snprintk(out + n, sizeof(out) - n, i ? ":%02X" : "%02X", bytes[i]);
	}
	return String(out);
}

} // namespace

#if defined(CONFIG_WIFI)

namespace {

constexpr int kMaxScanResults = 20;

struct ScanResult {
	char ssid[WIFI_SSID_MAX_LEN + 1];
	int8_t rssi;
};

ScanResult scanResults[kMaxScanResults];
int scanCount;
K_SEM_DEFINE(scanDone, 0, 1);
struct net_mgmt_event_callback scanCb;

void onScanEvent(struct net_mgmt_event_callback *cb, uint64_t event, struct net_if *)
{
	if (event == NET_EVENT_WIFI_SCAN_RESULT) {
		const auto *r = static_cast<const struct wifi_scan_result *>(cb->info);
		if (scanCount < kMaxScanResults) {
			ScanResult &out = scanResults[scanCount++];
			memcpy(out.ssid, r->ssid, r->ssid_length);
			out.ssid[r->ssid_length] = '\0';
			out.rssi = r->rssi;
		}
	} else if (event == NET_EVENT_WIFI_SCAN_DONE) {
		k_sem_give(&scanDone);
	}
}

struct net_if *wifiIface()
{
	return net_if_get_first_wifi();
}

bool ifaceStatus(struct wifi_iface_status &status)
{
	struct net_if *iface = wifiIface();
	return iface && net_mgmt(NET_REQUEST_WIFI_IFACE_STATUS, iface, &status, sizeof(status)) == 0 &&
	       status.state >= WIFI_STATE_ASSOCIATED;
}

IPAddress ipv4(const struct net_in_addr &addr)
{
	return IPAddress(addr.s4_addr[0], addr.s4_addr[1], addr.s4_addr[2], addr.s4_addr[3]);
}

} // namespace

wl_status_t WiFiClass::status()
{
	struct net_if *iface = wifiIface();
	return iface && net_if_is_up(iface) && net_if_ipv4_get_global_addr(iface, NET_ADDR_PREFERRED)
		       ? WL_CONNECTED
		       : WL_DISCONNECTED;
}

bool WiFiClass::begin(const char *ssid, const char *passphrase)
{
	struct net_if *iface = wifiIface();
	if (!iface || !ssid) {
		return false;
	}
	const size_t ssidLen = strlen(ssid);
	const size_t pskLen = passphrase ? strlen(passphrase) : 0;
	const enum wifi_security_type security =
		pskLen ? WIFI_SECURITY_TYPE_PSK : WIFI_SECURITY_TYPE_NONE;

	/* Saved as well, so the ESP32 joins it at the next boot before the
	 * sketch runs, and `wifi cred` shows what the SDK set. */
	wifi_credentials_set_personal(ssid, ssidLen, security, nullptr, 0, passphrase, pskLen, 0,
				      0, 0);

	struct wifi_connect_req_params params = {};
	params.ssid = reinterpret_cast<const uint8_t *>(ssid);
	params.ssid_length = ssidLen;
	params.psk = reinterpret_cast<const uint8_t *>(passphrase);
	params.psk_length = pskLen;
	params.security = security;
	params.channel = WIFI_CHANNEL_ANY;
	params.band = WIFI_FREQ_BAND_2_4_GHZ;
	params.mfp = WIFI_MFP_OPTIONAL;
	params.timeout = SYS_FOREVER_MS;
	return net_mgmt(NET_REQUEST_WIFI_CONNECT, iface, &params, sizeof(params)) == 0;
}

bool WiFiClass::disconnect(bool, bool eraseap)
{
	struct net_if *iface = wifiIface();
	if (eraseap) {
		wifi_credentials_delete_all();
	}
	return iface && net_mgmt(NET_REQUEST_WIFI_DISCONNECT, iface, nullptr, 0) == 0;
}

IPAddress WiFiClass::localIP()
{
	struct net_if *iface = wifiIface();
	struct net_in_addr *addr =
		iface ? net_if_ipv4_get_global_addr(iface, NET_ADDR_PREFERRED) : nullptr;
	return addr ? ipv4(*addr) : IPAddress();
}

IPAddress WiFiClass::gatewayIP()
{
	struct net_if *iface = wifiIface();
	return iface ? ipv4(net_if_ipv4_get_gw(iface)) : IPAddress();
}

String WiFiClass::macAddress()
{
	struct net_if *iface = wifiIface();
	struct net_linkaddr *link = iface ? net_if_get_link_addr(iface) : nullptr;
	return link ? hex(link->addr, link->len) : String();
}

String WiFiClass::SSID()
{
	struct wifi_iface_status s = {};
	return ifaceStatus(s) ? String(s.ssid) : String();
}

int32_t WiFiClass::RSSI()
{
	struct wifi_iface_status s = {};
	return ifaceStatus(s) ? s.rssi : 0;
}

int32_t WiFiClass::channel()
{
	struct wifi_iface_status s = {};
	return ifaceStatus(s) ? s.channel : 0;
}

int16_t WiFiClass::scanNetworks()
{
	struct net_if *iface = wifiIface();
	if (!iface) {
		return -1;
	}
	static bool registered;
	if (!registered) {
		net_mgmt_init_event_callback(&scanCb, onScanEvent,
					     NET_EVENT_WIFI_SCAN_RESULT | NET_EVENT_WIFI_SCAN_DONE);
		net_mgmt_add_event_callback(&scanCb);
		registered = true;
	}
	scanCount = 0;
	k_sem_reset(&scanDone);
	if (net_mgmt(NET_REQUEST_WIFI_SCAN, iface, nullptr, 0) != 0 ||
	    k_sem_take(&scanDone, K_SECONDS(10)) != 0) {
		return -1;
	}
	return scanCount;
}

String WiFiClass::SSID(uint8_t i)
{
	return i < scanCount ? String(scanResults[i].ssid) : String();
}

int32_t WiFiClass::RSSI(uint8_t i)
{
	return i < scanCount ? scanResults[i].rssi : 0;
}

void WiFiClass::scanDelete()
{
	scanCount = 0;
}

#else /* Thread */

namespace {

otInstance *ot()
{
	return openthread_get_default_instance();
}

} // namespace

wl_status_t WiFiClass::status()
{
	openthread_mutex_lock();
	const otDeviceRole role = otThreadGetDeviceRole(ot());
	openthread_mutex_unlock();
	return role >= OT_DEVICE_ROLE_CHILD ? WL_CONNECTED : WL_DISCONNECTED;
}

/* A Xenon joins its gateway's mesh with `atom mesh join`, not Wi-Fi. */
bool WiFiClass::begin(const char *, const char *)
{
	return false;
}

bool WiFiClass::disconnect(bool, bool)
{
	return false;
}

IPAddress WiFiClass::localIP()
{
	openthread_mutex_lock();
	const otIp6Address *eid = otThreadGetMeshLocalEid(ot());
	const IPAddress ip(IPv6, eid->mFields.m8);
	openthread_mutex_unlock();
	return ip;
}

IPAddress WiFiClass::gatewayIP()
{
	return IPAddress(IPv6);
}

String WiFiClass::macAddress()
{
	otExtAddress eui;
	openthread_mutex_lock();
	otLinkGetFactoryAssignedIeeeEui64(ot(), &eui);
	openthread_mutex_unlock();
	return hex(eui.m8, sizeof(eui.m8));
}

String WiFiClass::SSID()
{
	openthread_mutex_lock();
	const String name(otThreadGetNetworkName(ot()));
	openthread_mutex_unlock();
	return name;
}

int32_t WiFiClass::RSSI()
{
	int8_t rssi = 0;
	openthread_mutex_lock();
	if (otThreadGetParentAverageRssi(ot(), &rssi) != OT_ERROR_NONE) {
		rssi = 0;
	}
	openthread_mutex_unlock();
	return rssi;
}

int32_t WiFiClass::channel()
{
	openthread_mutex_lock();
	const uint8_t ch = otLinkGetChannel(ot());
	openthread_mutex_unlock();
	return ch;
}

int16_t WiFiClass::scanNetworks()
{
	return 0;
}

String WiFiClass::SSID(uint8_t)
{
	return String();
}

int32_t WiFiClass::RSSI(uint8_t)
{
	return 0;
}

void WiFiClass::scanDelete() {}

#endif
