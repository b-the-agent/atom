/* Pin the Particle module_info at 0x200 into the image (0x30200), right
 * after the nRF52840 vector table. */
. = 0x200;
KEEP(*(.particle_module_info))
