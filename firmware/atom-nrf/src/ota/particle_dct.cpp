#include "particle_dct.h"

#include <string.h>

#include <zephyr/device.h>
#include <zephyr/drivers/flash.h>
#include <zephyr/kernel.h>
#include <zephyr/logging/log.h>

extern "C" {
#include "littlefs1/lfs.h"
}

LOG_MODULE_REGISTER(particle_dct, LOG_LEVEL_INF);

namespace particle_dct {
namespace {

/* Device OS's filesystem on the MX25L3233F: the first 2 MB, 4 KB blocks
 * (hal/src/nRF52840/littlefs/filesystem.h). The bootloader mounts it with
 * these exact values. */
constexpr uint32_t kBlockSize = 4096;
constexpr uint32_t kBlockCount = 512;
constexpr uint32_t kDiskVersion = 0x00010001;
constexpr const char *kPath = "/sys/dct.bin";
/* offsetof(application_dct_t, flash_modules) in Device OS's dct.h. */
constexpr uint32_t kModulesOffset = 2852;
constexpr int kUpdateSlot = 1; /* slot 0 is the factory image */

const struct device *const flash = DEVICE_DT_GET(DT_NODELABEL(mx25l32));
K_MUTEX_DEFINE(lock);
bool writes_armed;

int bd_read(const struct lfs_config *, lfs_block_t block, lfs_off_t off, void *buf,
	    lfs_size_t size)
{
	return flash_read(flash, block * kBlockSize + off, buf, size) ? LFS_ERR_IO : 0;
}

int bd_prog(const struct lfs_config *, lfs_block_t block, lfs_off_t off, const void *buf,
	    lfs_size_t size)
{
	if (!writes_armed) {
		LOG_ERR("refused a write to the Particle filesystem");
		return LFS_ERR_IO;
	}
	return flash_write(flash, block * kBlockSize + off, buf, size) ? LFS_ERR_IO : 0;
}

int bd_erase(const struct lfs_config *, lfs_block_t block)
{
	if (!writes_armed) {
		LOG_ERR("refused an erase of the Particle filesystem");
		return LFS_ERR_IO;
	}
	return flash_erase(flash, block * kBlockSize, kBlockSize) ? LFS_ERR_IO : 0;
}

int bd_sync(const struct lfs_config *)
{
	return 0;
}

/* LittleFS reads the lookahead buffer as uint32_t words. */
__aligned(4) uint8_t read_buffer[256];
__aligned(4) uint8_t prog_buffer[256];
__aligned(4) uint8_t lookahead_buffer[128 / 8];
__aligned(4) uint8_t file_buffer[256];

const struct lfs_config config = {
	.context = nullptr,
	.read = bd_read,
	.prog = bd_prog,
	.erase = bd_erase,
	.sync = bd_sync,
	.read_size = 256,
	.prog_size = 256,
	.block_size = kBlockSize,
	.block_count = kBlockCount,
	.lookahead = 128,
	.read_buffer = read_buffer,
	.prog_buffer = prog_buffer,
	.lookahead_buffer = lookahead_buffer,
	.file_buffer = file_buffer,
};

lfs_t fs;

/* Finds the superblock in either block of the root pair without LittleFS:
 * block_size, block_count and version sit just before the "littlefs" magic. */
int find_superblock(uint32_t *block_size, uint32_t *block_count, uint32_t *version)
{
	for (uint32_t block = 0; block < 2; block++) {
		uint8_t head[64];
		if (flash_read(flash, block * kBlockSize, head, sizeof(head))) {
			return -EIO;
		}
		for (size_t i = 12; i + 8 <= sizeof(head); i++) {
			if (memcmp(&head[i], "littlefs", 8) == 0) {
				memcpy(block_size, &head[i - 12], 4);
				memcpy(block_count, &head[i - 8], 4);
				memcpy(version, &head[i - 4], 4);
				return 0;
			}
		}
	}
	return -ENOENT;
}

/* Refuses to touch a filesystem laid out differently from what the
 * bootloader expects; mounting it with other values could corrupt it. */
int check_layout()
{
	if (!device_is_ready(flash)) {
		return -ENODEV;
	}
	uint32_t block_size, block_count, version;
	int err = find_superblock(&block_size, &block_count, &version);
	if (err) {
		LOG_ERR("no LittleFS superblock in external flash (%d)", err);
		return err;
	}
	if (block_size != kBlockSize || block_count != kBlockCount ||
	    (version >> 16) != (kDiskVersion >> 16)) {
		LOG_ERR("unexpected filesystem: %u blocks of %u, version %08x", block_count,
			block_size, version);
		return -EINVAL;
	}
	return 0;
}

/* Opens the DCT and seeks to the module slots. */
int open_modules(lfs_file_t *file, int flags)
{
	int err = lfs_file_open(&fs, file, kPath, flags);
	if (err) {
		return err;
	}
	if (lfs_file_size(&fs, file) < (lfs_soff_t)(kModulesOffset + kSlots * sizeof(Module))) {
		lfs_file_close(&fs, file);
		return -EINVAL;
	}
	lfs_soff_t pos = lfs_file_seek(&fs, file, kModulesOffset, LFS_SEEK_SET);
	if (pos < 0) {
		lfs_file_close(&fs, file);
		return (int)pos;
	}
	return 0;
}

int read_locked(Module out[kSlots])
{
	int err = check_layout();
	if (err) {
		return err;
	}
	err = lfs_mount(&fs, &config);
	if (err) {
		LOG_ERR("cannot mount the Particle filesystem (%d)", err);
		return err;
	}
	lfs_file_t file;
	err = open_modules(&file, LFS_O_RDONLY);
	if (!err) {
		lfs_ssize_t n = lfs_file_read(&fs, &file, out, kSlots * sizeof(Module));
		err = n == (lfs_ssize_t)(kSlots * sizeof(Module)) ? 0 : (n < 0 ? (int)n : -EIO);
		lfs_file_close(&fs, &file);
	}
	lfs_unmount(&fs);
	return err;
}

class Locked {
public:
	Locked() { k_mutex_lock(&lock, K_FOREVER); }
	~Locked() { k_mutex_unlock(&lock); }
};

} // namespace

int superblock(uint32_t *block_size, uint32_t *block_count, uint32_t *version)
{
	Locked l;
	if (!device_is_ready(flash)) {
		return -ENODEV;
	}
	return find_superblock(block_size, block_count, version);
}

int read_modules(Module out[kSlots])
{
	Locked l;
	return read_locked(out);
}

int queue_update(uint32_t source, uint32_t length)
{
	Locked l;
	Module slots[kSlots];
	int err = read_locked(slots);
	if (err) {
		return err;
	}
	/* The bootloader clears a slot once it has copied it, so a pending one
	 * here is something unexpected. Leave it to a person. */
	for (int i = 1; i < kSlots; i++) {
		if (i != kUpdateSlot && slots[i].magic == 0xABCD) {
			LOG_ERR("slot %d already holds a pending update; not queueing", i);
			return -EBUSY;
		}
	}

	const Module update = {
		.magic = 0xABCD,
		.source_device = 1,      /* FLASH_SERIAL */
		.destination_device = 0, /* FLASH_INTERNAL */
		.source = source,
		.destination = 0x30000,
		.length = length,
		/* MODULE_VERIFY_CRC | _DESTINATION_IS_START_ADDRESS | _FUNCTION */
		.flags = 0x0E,
		.function = 3, /* MODULE_FUNCTION_MONO_FIRMWARE */
		.reserved = {0xFF, 0xFF},
	};

	err = lfs_mount(&fs, &config);
	if (err) {
		return err;
	}
	writes_armed = true;
	lfs_file_t file;
	err = open_modules(&file, LFS_O_WRONLY);
	if (!err) {
		err = lfs_file_seek(&fs, &file, kModulesOffset + kUpdateSlot * sizeof(Module),
				    LFS_SEEK_SET) < 0
			      ? -EIO
			      : 0;
		if (!err) {
			lfs_ssize_t n = lfs_file_write(&fs, &file, &update, sizeof(update));
			err = n == (lfs_ssize_t)sizeof(update) ? 0 : (n < 0 ? (int)n : -EIO);
		}
		/* Closing commits the write; its error is the one that matters. */
		int closed = lfs_file_close(&fs, &file);
		err = err ? err : closed;
	}
	writes_armed = false;
	lfs_unmount(&fs);
	if (err) {
		LOG_ERR("writing the update slot failed (%d)", err);
		return err;
	}

	err = read_locked(slots);
	if (err || memcmp(&slots[kUpdateSlot], &update, sizeof(update)) != 0) {
		LOG_ERR("the update slot did not read back (%d)", err);
		return err ? err : -EIO;
	}
	return 0;
}

} // namespace particle_dct
