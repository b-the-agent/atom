#ifndef ATOM_ATOM_H
#define ATOM_ATOM_H

#include <functional>
#include <string>

#include "AtomProtocol.h"

/*
 * Atom device API for Zephyr boards. Same model as the Arduino SDK:
 * cloud variables, remote functions, and the event bus. The wire protocol
 * comes from the shared AtomProtocol.cpp, so frames match the server
 * whether they leave by WebSocket or through an Atom Connect gateway.
 */
namespace atom {

using Value = atom::DeviceValue;
using Event = atom::DeviceEvent;
using FunctionHandler = std::function<int(const std::string &arg)>;
using EventHandler = std::function<void(const Event &event)>;
using Getter = std::function<Value()>;

void variable(const std::string &name, Getter getter);
void set_variable(const std::string &name, const Value &value);
void function(const std::string &name, FunctionHandler handler);
bool publish(const std::string &name, const std::string &data = "",
	     const std::string &fleet = "", bool is_private = false);
void subscribe(const std::string &prefix, EventHandler handler, const std::string &fleet = "");
bool connected();

/* Server URL and this device's token, persisted in settings. */
struct Config {
	std::string url;
	std::string token;
};
const Config &config();

/*
 * An uplink carries frames to the server: a WebSocket, or a TCP session
 * over Thread to a gateway. Exactly one is attached at a time.
 */
class Uplink {
public:
	virtual ~Uplink() = default;
	virtual bool send(const std::string &frame) = 0;
	virtual const char *name() const = 0;
	/* Drop the connection; the uplink reconnects with the current config. */
	virtual void restart() = 0;
};

void uplink_up(Uplink *uplink);
void uplink_down(Uplink *uplink);
void uplink_frame(const std::string &frame);

/* Frames for Atom Connect nodes (top-level "node") go to the gateway, if
 * built; the gateway sends its node.* frames up with gateway_send(). */
void gateway_frame(const std::string &frame);
bool gateway_send(const std::string &frame);
void gateway_uplink_changed(bool up);

} // namespace atom

#endif
