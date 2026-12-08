#include "gsm0710.h"

#include <errno.h>
#include <string.h>

#define FLAG 0xF9
#define EA 0x01
#define CR 0x02
#define PF 0x10

#define SABM 0x2F
#define UA 0x63
#define DM 0x0F
#define DISC 0x43
#define UIH 0xEF

/* Control channel message types, already shifted into place. */
#define CTRL_TEST 0x20
#define CTRL_MSC 0xE0
#define CTRL_NSC 0x10

/* V.24 signals in an MSC, already shifted past the EA bit. */
#define V24_FC 0x02
#define V24_RTC 0x04
#define V24_RTR 0x08

#define T1_MS 300
#define N2 5

enum { RX_FLAG, RX_ADDR, RX_CTRL, RX_LEN0, RX_LEN1, RX_DATA, RX_FCS, RX_END };

static uint8_t crc_byte(uint8_t crc, uint8_t b)
{
	crc ^= b;
	for (int i = 0; i < 8; i++) {
		crc = (crc & 1) ? (crc >> 1) ^ 0xE0 : crc >> 1;
	}
	return crc;
}

static uint8_t fcs(const uint8_t *data, size_t len)
{
	uint8_t crc = 0xFF;

	for (size_t i = 0; i < len; i++) {
		crc = crc_byte(crc, data[i]);
	}
	return 0xFF - crc;
}

/* We are always the initiator: our commands and our UIH data carry C/R=1,
 * our responses C/R=0. */
static int send_frame(struct gsm0710 *mux, uint8_t dlci, uint8_t ctrl, bool command,
		      const uint8_t *data, size_t len)
{
	uint8_t head[5];
	size_t hlen = len > 0x7F ? 5 : 4;
	uint8_t tail[2];
	int err;

	head[0] = FLAG;
	head[1] = (dlci << 2) | (command ? CR : 0) | EA;
	head[2] = ctrl;
	if (hlen == 4) {
		head[3] = (len << 1) | EA;
	} else {
		head[3] = (len & 0x7F) << 1;
		head[4] = len >> 7;
	}
	tail[0] = fcs(head + 1, hlen - 1);
	tail[1] = FLAG;

	err = mux->write(mux->ctx, head, hlen);
	if (!err && len) {
		err = mux->write(mux->ctx, data, len);
	}
	if (!err) {
		err = mux->write(mux->ctx, tail, sizeof(tail));
	}
	return err;
}

static int send_control(struct gsm0710 *mux, uint8_t type, bool command, const uint8_t *data,
			uint8_t len)
{
	uint8_t msg[2 + 8];

	if (len > 8) {
		return -EINVAL;
	}
	msg[0] = type | (command ? CR : 0) | EA;
	msg[1] = (len << 1) | EA;
	memcpy(msg + 2, data, len);
	return send_frame(mux, 0, UIH, command, msg, 2 + len);
}

static int send_msc(struct gsm0710 *mux, uint8_t dlci)
{
	const uint8_t value[2] = {(dlci << 2) | CR | EA, V24_RTC | V24_RTR | EA};

	return send_control(mux, CTRL_MSC, true, value, sizeof(value));
}

static void set_state(struct gsm0710 *mux, uint8_t dlci, enum gsm0710_state state)
{
	struct gsm0710_channel *ch = &mux->ch[dlci];

	if (ch->state == state) {
		return;
	}
	ch->state = state;
	if (state == GSM0710_OPEN && dlci != 0) {
		ch->msc_pending = true;
	}
	if (state != GSM0710_OPEN) {
		ch->remote_fc = false;
	}
	if (mux->on_state) {
		mux->on_state(mux->ctx, dlci, state);
	}
}

void gsm0710_init(struct gsm0710 *mux, gsm0710_write_fn write, gsm0710_data_fn on_data,
		  gsm0710_state_fn on_state, void *ctx)
{
	memset(mux, 0, sizeof(*mux));
	mux->write = write;
	mux->on_data = on_data;
	mux->on_state = on_state;
	mux->ctx = ctx;
	mux->keepalive_ms = 5000;
	mux->keepalive_max_missed = 5;
}

int gsm0710_open(struct gsm0710 *mux, uint8_t dlci, uint32_t now_ms)
{
	struct gsm0710_channel *ch;

	if (dlci >= GSM0710_MAX_DLCI) {
		return -EINVAL;
	}
	if (dlci != 0 && mux->ch[0].state != GSM0710_OPEN) {
		return -ENOTCONN;
	}
	ch = &mux->ch[dlci];
	if (ch->state == GSM0710_OPEN) {
		return 0;
	}
	ch->retries = 0;
	ch->sent_at = now_ms;
	set_state(mux, dlci, GSM0710_OPENING);
	if (dlci == 0) {
		mux->last_keepalive = now_ms;
		mux->keepalive_missed = 0;
		mux->keepalive_pending = false;
		mux->dead = false;
	}
	return send_frame(mux, dlci, SABM | PF, true, NULL, 0);
}

int gsm0710_write(struct gsm0710 *mux, uint8_t dlci, const uint8_t *data, size_t len)
{
	if (dlci == 0 || dlci >= GSM0710_MAX_DLCI || len > GSM0710_MAX_FRAME) {
		return -EINVAL;
	}
	if (mux->ch[dlci].state != GSM0710_OPEN) {
		return -ENOTCONN;
	}
	if (mux->ch[dlci].remote_fc) {
		return -EAGAIN;
	}
	return send_frame(mux, dlci, UIH, true, data, len);
}

static void on_control(struct gsm0710 *mux, const uint8_t *msg, size_t len)
{
	uint8_t type;
	bool command;
	size_t vlen;
	const uint8_t *value;

	if (len < 2) {
		return;
	}
	type = msg[0] & ~(CR | EA);
	command = msg[0] & CR;
	vlen = msg[1] >> 1;
	value = msg + 2;
	if (vlen > len - 2) {
		return;
	}

	if (!command) {
		if (type == CTRL_TEST) {
			mux->keepalive_pending = false;
			mux->keepalive_missed = 0;
		}
		return;
	}

	switch (type) {
	case CTRL_TEST:
		send_control(mux, CTRL_TEST, false, value, vlen);
		break;
	case CTRL_MSC:
		if (vlen >= 2) {
			uint8_t dlci = value[0] >> 2;

			if (dlci < GSM0710_MAX_DLCI) {
				mux->ch[dlci].remote_fc = value[1] & V24_FC;
			}
		}
		send_control(mux, CTRL_MSC, false, value, vlen);
		break;
	default: {
		uint8_t unsupported = msg[0];

		send_control(mux, CTRL_NSC, false, &unsupported, 1);
		break;
	}
	}
}

static void on_frame(struct gsm0710 *mux)
{
	uint8_t dlci = mux->rx_addr >> 2;
	uint8_t ctrl = mux->rx_ctrl & ~PF;

	if (dlci >= GSM0710_MAX_DLCI) {
		return;
	}

	switch (ctrl) {
	case UA:
		if (mux->ch[dlci].state == GSM0710_OPENING) {
			set_state(mux, dlci, GSM0710_OPEN);
		} else if (mux->ch[dlci].state == GSM0710_OPEN) {
			/* answer to a DISC we never sent; ignore */
		}
		break;
	case DM:
	case 0x04: /* Particle's gsm0710muxer encodes DM this way */
		set_state(mux, dlci, GSM0710_CLOSED);
		break;
	case DISC:
		send_frame(mux, dlci, UA | PF, false, NULL, 0);
		set_state(mux, dlci, GSM0710_CLOSED);
		if (dlci == 0) {
			for (int i = 1; i < GSM0710_MAX_DLCI; i++) {
				set_state(mux, i, GSM0710_CLOSED);
			}
		}
		break;
	case UIH:
		if (dlci == 0) {
			on_control(mux, mux->rx_buf, mux->rx_len);
		} else if (mux->ch[dlci].state == GSM0710_OPEN && mux->on_data) {
			mux->on_data(mux->ctx, dlci, mux->rx_buf, mux->rx_len);
		}
		break;
	default:
		break;
	}
}

void gsm0710_feed(struct gsm0710 *mux, const uint8_t *data, size_t len, uint32_t now_ms)
{
	(void)now_ms;

	for (size_t i = 0; i < len; i++) {
		uint8_t b = data[i];

		switch (mux->rx_state) {
		case RX_FLAG:
			if (b == FLAG) {
				mux->rx_state = RX_ADDR;
			}
			break;
		case RX_ADDR:
			if (b == FLAG) {
				break; /* back-to-back flags */
			}
			if (!(b & EA) || (b >> 2) >= GSM0710_MAX_DLCI) {
				mux->rx_state = RX_FLAG; /* noise, resync on the next flag */
				break;
			}
			mux->rx_addr = b;
			mux->rx_fcs = crc_byte(0xFF, b);
			mux->rx_state = RX_CTRL;
			break;
		case RX_CTRL:
			switch (b & ~PF) {
			case SABM: case UA: case DM: case 0x04: case DISC: case UIH:
				break;
			default:
				mux->rx_state = b == FLAG ? RX_ADDR : RX_FLAG;
				continue;
			}
			mux->rx_ctrl = b;
			mux->rx_fcs = crc_byte(mux->rx_fcs, b);
			mux->rx_state = RX_LEN0;
			break;
		case RX_LEN0:
			mux->rx_fcs = crc_byte(mux->rx_fcs, b);
			mux->rx_len = b >> 1;
			mux->rx_pos = 0;
			if (b & EA) {
				mux->rx_state = mux->rx_len ? RX_DATA : RX_FCS;
				if (mux->rx_len > sizeof(mux->rx_buf)) {
					mux->rx_state = RX_FLAG;
				}
			} else {
				mux->rx_state = RX_LEN1;
			}
			break;
		case RX_LEN1:
			mux->rx_fcs = crc_byte(mux->rx_fcs, b);
			mux->rx_len |= (uint16_t)b << 7;
			mux->rx_state = mux->rx_len ? RX_DATA : RX_FCS;
			/* A corrupt length would swallow the frames after it. */
			if (mux->rx_len > sizeof(mux->rx_buf)) {
				mux->rx_state = RX_FLAG;
			}
			break;
		case RX_DATA:
			if (mux->rx_pos < sizeof(mux->rx_buf)) {
				mux->rx_buf[mux->rx_pos] = b;
			}
			if (++mux->rx_pos == mux->rx_len) {
				mux->rx_state = RX_FCS;
			}
			break;
		case RX_FCS:
			/* UIH frames are checked over the header only; the other
			 * types carry no data here, so the same check covers them. */
			mux->rx_fcs = crc_byte(mux->rx_fcs, b);
			mux->rx_state = RX_END;
			break;
		case RX_END:
			if (b == FLAG && mux->rx_fcs == 0xCF &&
			    mux->rx_len <= sizeof(mux->rx_buf)) {
				on_frame(mux);
			}
			/* The closing flag may also open the next frame. */
			mux->rx_state = b == FLAG ? RX_ADDR : RX_FLAG;
			break;
		}
	}
}

bool gsm0710_poll(struct gsm0710 *mux, uint32_t now_ms)
{
	for (uint8_t dlci = 0; dlci < GSM0710_MAX_DLCI; dlci++) {
		struct gsm0710_channel *ch = &mux->ch[dlci];

		if (ch->state == GSM0710_OPENING && now_ms - ch->sent_at >= T1_MS) {
			if (++ch->retries > N2) {
				set_state(mux, dlci, GSM0710_CLOSED);
				continue;
			}
			ch->sent_at = now_ms;
			send_frame(mux, dlci, SABM | PF, true, NULL, 0);
		}
		if (ch->state == GSM0710_OPEN && ch->msc_pending) {
			ch->msc_pending = send_msc(mux, dlci) != 0;
		}
	}

	if (mux->ch[0].state == GSM0710_OPEN && mux->keepalive_ms &&
	    now_ms - mux->last_keepalive >= mux->keepalive_ms) {
		static const uint8_t ping[] = {'a', 't', 'm'};

		if (mux->keepalive_pending && ++mux->keepalive_missed >= mux->keepalive_max_missed) {
			mux->dead = true;
		}
		mux->keepalive_pending = true;
		mux->last_keepalive = now_ms;
		send_control(mux, CTRL_TEST, true, ping, sizeof(ping));
	}

	return !mux->dead;
}
