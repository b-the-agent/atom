#include "atom.h"

#include "AtomJson.h"

#include <map>
#include <ArduinoJson.h>
#include <vector>

#include <zephyr/kernel.h>
#include <zephyr/logging/log.h>
#include <zephyr/settings/settings.h>
#include <zephyr/shell/shell.h>

LOG_MODULE_REGISTER(atom_core, LOG_LEVEL_INF);

namespace atom {
namespace {

struct Variable {
	Getter getter;
	Value last;
	bool sent = false;
};

struct Subscription {
	std::string prefix;
	std::string fleet;
	EventHandler handler;
};

K_MUTEX_DEFINE(lock);
Uplink *active;
Config cfg;
std::map<std::string, Variable> variables;
std::map<std::string, FunctionHandler> functions;
std::vector<Subscription> subscriptions;

class Locked {
public:
	Locked() { k_mutex_lock(&lock, K_FOREVER); }
	~Locked() { k_mutex_unlock(&lock); }
};

bool send(const std::string &frame)
{
	return active && active->send(frame);
}

void send_hello()
{
	std::map<std::string, Value> snapshot;
	for (auto &[name, var] : variables) {
		var.last = var.getter();
		var.sent = true;
		snapshot[name] = var.last;
	}
	std::vector<std::string> names;
	for (const auto &[name, handler] : functions) {
		names.push_back(name);
	}
	send(buildHelloFrame(snapshot, names, CONFIG_ATOM_FIRMWARE_VERSION));
	for (const auto &sub : subscriptions) {
		send(buildSubscribeFrame(sub.prefix, sub.fleet));
	}
}

void sync_variables()
{
	for (auto &[name, var] : variables) {
		Value now = var.getter();
		if (!var.sent || now != var.last) {
			var.last = now;
			var.sent = true;
			send(buildVariableSetFrame(name, now));
		}
	}
}

/* --- settings: atom/url, atom/token ------------------------------------- */

int settings_set(const char *key, size_t len, settings_read_cb read, void *arg)
{
	std::string *target = nullptr;
	if (strcmp(key, "url") == 0) {
		target = &cfg.url;
	} else if (strcmp(key, "token") == 0) {
		target = &cfg.token;
	} else {
		return -ENOENT;
	}
	std::string value(len, '\0');
	ssize_t n = read(arg, value.data(), len);
	if (n < 0) {
		return n;
	}
	value.resize(n);
	*target = value;
	return 0;
}

SETTINGS_STATIC_HANDLER_DEFINE(atom, "atom", nullptr, settings_set, nullptr, nullptr);

void worker(void *, void *, void *)
{
	uint32_t last_ping = 0;

	for (;;) {
		k_sleep(K_SECONDS(1));
		Locked l;
		if (!active) {
			continue;
		}
		sync_variables();
		uint32_t now = k_uptime_seconds();
		if (now - last_ping >= 25) {
			last_ping = now;
			send(buildPingFrame());
		}
	}
}

K_THREAD_DEFINE(atom_worker, 3072, worker, nullptr, nullptr, nullptr, K_PRIO_PREEMPT(10), 0,
		0);

} // namespace

const Config &config()
{
	return cfg;
}

void variable(const std::string &name, Getter getter)
{
	Locked l;
	variables[name] = Variable{std::move(getter)};
}

void set_variable(const std::string &name, const Value &value)
{
	variable(name, [value] { return value; });
}

void function(const std::string &name, FunctionHandler handler)
{
	Locked l;
	functions[name] = std::move(handler);
}

bool publish(const std::string &name, const std::string &data, const std::string &fleet,
	     bool is_private)
{
	Locked l;
	return send(buildPublishFrame(name, data, fleet, is_private));
}

void subscribe(const std::string &prefix, EventHandler handler, const std::string &fleet)
{
	Locked l;
	subscriptions.push_back({prefix, fleet, std::move(handler)});
	send(buildSubscribeFrame(prefix, fleet));
}

bool gateway_send(const std::string &frame)
{
	Locked l;
	return send(frame);
}

bool connected()
{
	Locked l;
	return active != nullptr;
}

void uplink_up(Uplink *uplink)
{
	{
		Locked l;
		active = uplink;
		LOG_INF("cloud connected over %s", uplink->name());
		send_hello();
	}
	gateway_uplink_changed(true);
}

void uplink_down(Uplink *uplink)
{
	{
		Locked l;
		if (active != uplink) {
			return;
		}
		active = nullptr;
		LOG_WRN("cloud disconnected (%s)", uplink->name());
	}
	gateway_uplink_changed(false);
}

void uplink_frame(const std::string &text)
{
	{
		/* A full parse with the SDK's parser costs a little heap for a moment;
		 * a filtered parse would be a second copy of the parser in flash. */
		JsonDocument head;
		atom::parseJson(head, text.c_str());
		if (head["node"].is<const char *>()) {
			gateway_frame(text);
			return;
		}
	}

	IncomingFrame frame;
	if (!parseIncomingFrame(text, frame)) {
		return;
	}

	Locked l;
	switch (frame.type) {
	case IncomingFrameType::Event:
		for (const auto &sub : subscriptions) {
			if ((sub.fleet.empty() || sub.fleet == frame.event.fleet) &&
			    matchEventPrefix(sub.prefix, frame.event.name)) {
				sub.handler(frame.event);
			}
		}
		break;
	case IncomingFrameType::FunctionCall: {
		auto it = functions.find(frame.functionCall.name);
		if (it == functions.end()) {
			send(buildFunctionResultFrame(frame.functionCall.callId, -1,
						      "unknown function: " + frame.functionCall.name));
			break;
		}
		int rc = it->second(frame.functionCall.arg);
		send(buildFunctionResultFrame(frame.functionCall.callId, rc));
		break;
	}
	case IncomingFrameType::OtaUpdate:
		send(buildOtaStatusFrame(frame.otaUpdate.deploymentId, "failed", 0,
					 "OTA is not supported on this board yet"));
		break;
	case IncomingFrameType::Error:
		LOG_WRN("server error: %s", frame.errorMessage.c_str());
		break;
	default:
		break;
	}
}

__attribute__((weak)) void gateway_frame(const std::string &)
{
}

__attribute__((weak)) void gateway_uplink_changed(bool)
{
}

} // namespace atom

/* --- shell --------------------------------------------------------------- */

static int cmd_cloud(const struct shell *sh, size_t argc, char **argv)
{
	int err = settings_save_one("atom/url", argv[1], strlen(argv[1]));
	if (!err) {
		err = settings_save_one("atom/token", argv[2], strlen(argv[2]));
	}
	if (err) {
		shell_error(sh, "could not save (%d)", err);
		return err;
	}
	settings_load_subtree("atom");
	{
		atom::Locked l;
		if (atom::active) {
			atom::active->restart();
		}
	}
	shell_print(sh, "saved; the uplink reconnects with the new settings");
	return 0;
}

static int cmd_status(const struct shell *sh, size_t argc, char **argv)
{
	shell_print(sh, "server %s, token %s, cloud %s", atom::config().url.empty() ? "(unset)" : atom::config().url.c_str(),
		    atom::config().token.empty() ? "unset" : "set",
		    atom::connected() ? "connected" : "disconnected");
	return 0;
}

static int cmd_publish(const struct shell *sh, size_t argc, char **argv)
{
	bool ok = atom::publish(argv[1], argc > 2 ? argv[2] : "");
	shell_print(sh, "%s", ok ? "published" : "not connected");
	return ok ? 0 : -ENOTCONN;
}

SHELL_STATIC_SUBCMD_SET_CREATE(cloud_cmds,
	SHELL_CMD_ARG(set, NULL, "Set the server and device token: atom cloud set <url> <token>",
		      cmd_cloud, 3, 0),
	SHELL_CMD(status, NULL, "Cloud connection state", cmd_status),
	SHELL_CMD_ARG(publish, NULL, "Publish an event: atom cloud publish <name> [data]",
		      cmd_publish, 2, 1),
	SHELL_SUBCMD_SET_END);
SHELL_SUBCMD_ADD((atom), cloud, &cloud_cmds, "Atom cloud", NULL, 0, 0);
