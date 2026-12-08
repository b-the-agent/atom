#!/usr/bin/env python3
"""Finish an Atom image for the Particle bootloader.

Checks that the module_info sits at 0x30200 and points at the image start,
writes the end address, and appends the big-endian CRC32 Device OS expects.
"""

import argparse
import struct
import sys
import zlib

ROM_START = 0x30000
INFO_OFFSET = 0x200
ROM_END = 0xF4000  # Particle bootloader starts here


def fail(message):
    sys.exit(f"particle_module: {message}")


parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("bin_in")
parser.add_argument("bin_out")
args = parser.parse_args()

image = bytearray(open(args.bin_in, "rb").read())
start, end = struct.unpack_from("<II", image, INFO_OFFSET)
if start != ROM_START:
    fail(f"module_info at {INFO_OFFSET:#x} points at {start:#x}, not {ROM_START:#x}")
if end != 0:
    fail("module_info end address is already set; pass the raw zephyr.bin")

end = ROM_START + len(image)
if end + 4 > ROM_END:
    fail(f"image ends at {end + 4:#x}, past the bootloader at {ROM_END:#x}")

struct.pack_into("<I", image, INFO_OFFSET + 4, end)
image += zlib.crc32(image).to_bytes(4, "big")
open(args.bin_out, "wb").write(image)
print(f"particle_module: {args.bin_out} {ROM_START:#x}-{end + 4:#x} ({len(image)} bytes)")
