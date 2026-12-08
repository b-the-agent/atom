#ifndef ATOM_PARTICLE_H
#define ATOM_PARTICLE_H

#if defined(CONFIG_BOARD_PARTICLE_ARGON)
#define PARTICLE_PLATFORM_ID 12
#define PARTICLE_PLATFORM_NAME "argon"
#elif defined(CONFIG_BOARD_PARTICLE_BORON)
#define PARTICLE_PLATFORM_ID 13
#define PARTICLE_PLATFORM_NAME "boron"
#elif defined(CONFIG_BOARD_PARTICLE_XENON)
#define PARTICLE_PLATFORM_ID 14
#define PARTICLE_PLATFORM_NAME "xenon"
#else
#error "Atom nRF firmware supports the Particle Argon, Boron, and Xenon"
#endif

/* Reboots into the Particle bootloader's USB DFU mode (blinking yellow). */
void particle_enter_dfu(void);

#endif
