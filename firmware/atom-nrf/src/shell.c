#include <stdlib.h>

#include <zephyr/shell/shell.h>
#include <zephyr/sys/sys_heap.h>

/* Root of the `atom` shell command; C++ files add subcommands to it. */
SHELL_SUBCMD_SET_CREATE(atom_cmds, (atom));
SHELL_CMD_REGISTER(atom, &atom_cmds, "Atom device commands", NULL);

int malloc_runtime_stats_get(struct sys_memory_stats *stats);

static int cmd_mem(const struct shell *sh, size_t argc, char **argv)
{
	struct sys_memory_stats stats;

	if (malloc_runtime_stats_get(&stats) == 0) {
		shell_print(sh, "heap: %zu used, %zu peak, %zu free", stats.allocated_bytes,
			    stats.max_allocated_bytes, stats.free_bytes);
	}
	return 0;
}

SHELL_SUBCMD_ADD((atom), mem, NULL, "Show C++ heap use (`mbedtls heap` for TLS)", cmd_mem, 1,
		 0);
