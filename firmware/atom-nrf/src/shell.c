#include <zephyr/shell/shell.h>

/* Root of the `atom` shell command; C++ files add subcommands to it. */
SHELL_SUBCMD_SET_CREATE(atom_cmds, (atom));
SHELL_CMD_REGISTER(atom, &atom_cmds, "Atom device commands", NULL);
