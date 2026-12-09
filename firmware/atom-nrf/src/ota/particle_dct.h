/*
 * The Particle bootloader's update queue. Device OS keeps its DCT, a
 * settings record that includes five "flash module" slots, as the file
 * /sys/dct.bin on a LittleFS v1 filesystem at the start of the external
 * flash. At every boot the bootloader copies each pending slot's image into
 * internal flash, after checking its platform, start address, function and
 * CRC. Atom queues an update by writing slot 1 the way Device OS does.
 *
 * The filesystem must stay readable by the bootloader, which formats it
 * (and so wipes the DCT) when it cannot mount it, so it is only ever
 * written through Particle's own LittleFS v1 (littlefs1/), never formatted,
 * and flash writes are refused except inside queue_update().
 */
#pragma once

#include <stdint.h>

namespace particle_dct {

/* platform_flash_modules_t, 20 bytes. */
struct __attribute__((packed)) Module {
	uint16_t magic; /* 0xABCD pending, 0x0FAC factory image, else unused */
	uint8_t source_device;
	uint8_t destination_device;
	uint32_t source;
	uint32_t destination;
	uint32_t length;
	uint8_t flags;
	uint8_t function;
	uint8_t reserved[2];
};
static_assert(sizeof(Module) == 20, "the bootloader reads 20-byte slots");

constexpr int kSlots = 5;

/* Reads the five slots. Never writes. Returns 0 or a negative error. */
int read_modules(Module out[kSlots]);

/* Queues the image at `source` in external flash, `length` bytes including
 * its CRC, for the bootloader to copy to 0x30000 at the next boot. Reads
 * the slot back to check it. Returns 0 or a negative error. */
int queue_update(uint32_t source, uint32_t length);

/* Superblock block size and count as found on flash, for diagnostics. */
int superblock(uint32_t *block_size, uint32_t *block_count, uint32_t *version);

} // namespace particle_dct
