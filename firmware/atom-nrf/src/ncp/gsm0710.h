/*
 * 3GPP TS 27.010 basic-option multiplexer, initiator side, sized for the
 * Particle Argon's ESP32 NCP firmware. Unlike a byte-stream CMUX, every
 * UIH frame is handed over whole, because the NCP carries one Ethernet
 * frame per mux frame.
 *
 * Plain C with no RTOS calls: the owner feeds received bytes in, supplies
 * a write function, and calls gsm0710_poll() for keepalives and retries.
 */

#ifndef ATOM_GSM0710_H
#define ATOM_GSM0710_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#define GSM0710_MAX_DLCI 4
#define GSM0710_MAX_FRAME 1536

enum gsm0710_state {
	GSM0710_CLOSED,
	GSM0710_OPENING,
	GSM0710_OPEN,
};

struct gsm0710;

typedef int (*gsm0710_write_fn)(void *ctx, const uint8_t *data, size_t len);
typedef void (*gsm0710_data_fn)(void *ctx, uint8_t dlci, const uint8_t *data, size_t len);
typedef void (*gsm0710_state_fn)(void *ctx, uint8_t dlci, enum gsm0710_state state);

struct gsm0710_channel {
	enum gsm0710_state state;
	uint8_t retries;
	uint32_t sent_at;
	bool remote_fc;      /* peer asked us to stop sending */
	bool msc_pending;    /* our modem status still needs sending */
};

struct gsm0710 {
	gsm0710_write_fn write;
	gsm0710_data_fn on_data;
	gsm0710_state_fn on_state;
	void *ctx;

	uint32_t keepalive_ms;
	uint8_t keepalive_max_missed;

	struct gsm0710_channel ch[GSM0710_MAX_DLCI];
	uint32_t last_keepalive;
	bool keepalive_pending;
	uint8_t keepalive_missed;
	bool dead;

	/* receive parser */
	uint8_t rx_state;
	uint8_t rx_addr;
	uint8_t rx_ctrl;
	uint8_t rx_fcs;
	uint16_t rx_len;
	uint16_t rx_pos;
	uint8_t rx_buf[GSM0710_MAX_FRAME];
};

void gsm0710_init(struct gsm0710 *mux, gsm0710_write_fn write, gsm0710_data_fn on_data,
		  gsm0710_state_fn on_state, void *ctx);

/* Starts opening a channel (DLCI 0 first). Completion arrives through
 * on_state; gsm0710_poll() retries unanswered SABMs. */
int gsm0710_open(struct gsm0710 *mux, uint8_t dlci, uint32_t now_ms);

/* Sends one frame on an open channel. Returns -EAGAIN while the peer has
 * flow control on, -ENOTCONN if the channel is not open. */
int gsm0710_write(struct gsm0710 *mux, uint8_t dlci, const uint8_t *data, size_t len);

void gsm0710_feed(struct gsm0710 *mux, const uint8_t *data, size_t len, uint32_t now_ms);

/* Retries, keepalives, and pending modem status. Returns false once the
 * peer has missed keepalive_max_missed keepalives in a row. */
bool gsm0710_poll(struct gsm0710 *mux, uint32_t now_ms);

#endif
