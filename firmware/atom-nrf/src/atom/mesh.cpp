/*
 * Thread network key handling. No key ships in the firmware: each board
 * starts on OpenThread's own random key, the gateway's network becomes the
 * site's network, and nodes are moved onto it with `atom mesh join`.
 * Anyone with the key can answer Atom Connect discovery and collect node
 * tokens, so it is shown only on this USB console.
 */

#include <zephyr/kernel.h>
#include <zephyr/shell/shell.h>

#include <openthread.h>
#include <openthread/thread.h>
#include <openthread/ip6.h>

static int parse_key(const char *hex, otNetworkKey &key)
{
	size_t n = 0;

	for (const char *p = hex; *p && n < 2 * OT_NETWORK_KEY_SIZE; p++) {
		if (*p == ':') {
			continue;
		}
		int v = (*p >= '0' && *p <= '9')   ? *p - '0'
			: (*p >= 'a' && *p <= 'f') ? *p - 'a' + 10
			: (*p >= 'A' && *p <= 'F') ? *p - 'A' + 10
						   : -1;
		if (v < 0) {
			return -EINVAL;
		}
		key.m8[n / 2] = (n % 2) ? (key.m8[n / 2] | v) : (v << 4);
		n++;
	}
	return n == 2 * OT_NETWORK_KEY_SIZE ? 0 : -EINVAL;
}

static int cmd_key(const struct shell *sh, size_t argc, char **argv)
{
	otNetworkKey key;
	char hex[2 * OT_NETWORK_KEY_SIZE + 1];

	openthread_mutex_lock();
	otThreadGetNetworkKey(openthread_get_default_instance(), &key);
	openthread_mutex_unlock();
	for (int i = 0; i < OT_NETWORK_KEY_SIZE; i++) {
		snprintk(hex + 2 * i, 3, "%02x", key.m8[i]);
	}
	shell_print(sh, "%s", hex);
	shell_print(sh, "On each node: atom mesh join %s", hex);
	return 0;
}

static int cmd_join(const struct shell *sh, size_t argc, char **argv)
{
	otNetworkKey key = {};
	otInstance *ot = openthread_get_default_instance();

	if (parse_key(argv[1], key)) {
		shell_error(sh, "the key is 32 hex digits");
		return -EINVAL;
	}

	openthread_mutex_lock();
	otThreadSetEnabled(ot, false);
	otError err = otThreadSetNetworkKey(ot, &key);
	if (err == OT_ERROR_NONE) {
		err = otThreadSetEnabled(ot, true);
	}
	openthread_mutex_unlock();

	if (err != OT_ERROR_NONE) {
		shell_error(sh, "could not change the network key (%d)", err);
		return -EIO;
	}
	shell_print(sh, "rejoining with the new key; `ot state` shows child or router once attached");
	return 0;
}

SHELL_STATIC_SUBCMD_SET_CREATE(mesh_cmds,
	SHELL_CMD(key, NULL, "Show this network's key (run on the gateway)", cmd_key),
	SHELL_CMD_ARG(join, NULL, "Join the gateway's network: atom mesh join <key>", cmd_join, 2,
		      0),
	SHELL_SUBCMD_SET_END);
SHELL_SUBCMD_ADD((atom), mesh, &mesh_cmds, "Thread network", NULL, 0, 0);
