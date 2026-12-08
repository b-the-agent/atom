/*
 * Particle Gen3 bootloader compatibility.
 *
 * The factory bootloader jumps to 0x30000 and finds a module_info_t at
 * 0x30200, the layout Device OS uses for its system part. Keeping that
 * header lets Atom be flashed with plain `dfu-util` while the Particle
 * bootloader and SoftDevice stay intact, so a board can always go back to
 * Device OS. scripts/particle_module.py fills in the end address and CRC.
 */

#include <stdint.h>

#include "particle.h"

struct particle_module_info {
	const void *module_start_address;
	const void *module_end_address;
	uint8_t reserved;
	uint8_t flags;
	uint16_t module_version;
	uint16_t platform_id;
	uint8_t module_function;
	uint8_t module_index;
	uint32_t dependency;
	uint32_t dependency2;
};

extern const char _vector_start[];

__attribute__((section(".particle_module_info"), used))
const struct particle_module_info particle_module_info = {
	.module_start_address = _vector_start,
	.module_end_address = 0,
	.module_version = 0x138,
	.platform_id = PARTICLE_PLATFORM_ID,
	.module_function = 3, /* MODULE_FUNCTION_MONO_FIRMWARE */
	.module_index = 0,
};
