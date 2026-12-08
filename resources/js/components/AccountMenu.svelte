<script lang="ts">
    import { Link, page, router, useForm } from '@inertiajs/svelte';
    import type { Auth } from '@/types/deviceos';

    const auth = $derived(page.props.auth as Auth);
    const memberships = $derived(auth.memberships ?? []);

    let open = $state(false);
    let creating = $state(false);
    let alignLeft = $state(false);
    let root: HTMLDivElement | undefined = $state();

    const newTeam = useForm({ name: '' });

    const MENU_WIDTH = 288;

    // The header wraps on narrow screens and puts the trigger at the left edge.
    function toggle() {
        if (open) {
            close();
            return;
        }
        alignLeft = (root?.getBoundingClientRect().right ?? MENU_WIDTH) < MENU_WIDTH + 16;
        open = true;
    }

    function close() {
        open = false;
        creating = false;
        newTeam.resetAndClearErrors();
    }

    function handleWindowClick(e: MouseEvent) {
        if (open && root && !root.contains(e.target as Node)) {
            close();
        }
    }

    function handleKeydown(e: KeyboardEvent) {
        if (open && e.key === 'Escape') {
            close();
        }
    }

    function switchTeam(teamId: number) {
        if (teamId === auth.team?.id) {
            close();
            return;
        }
        router.put('/current-team', { team_id: teamId }, { onFinish: close });
    }

    function createTeam(e: SubmitEvent) {
        e.preventDefault();
        newTeam.post('/teams', { errorBag: 'createTeam', onSuccess: close });
    }

    function signOut() {
        router.post('/logout');
    }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleKeydown} />

<div class="relative" bind:this={root}>
    <button
        type="button"
        onclick={toggle}
        aria-expanded={open}
        aria-controls="account-menu"
        class="inline-flex max-w-56 cursor-pointer items-center gap-2 rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-1.5 text-xs text-zinc-200 transition hover:border-zinc-700 focus:outline-none focus-visible:ring-2 focus-visible:ring-cyan-500/40"
    >
        <span class="sr-only">Team:</span>
        <span class="truncate font-medium">{auth.team?.name}</span>
        <span class="text-zinc-500" aria-hidden="true">▾</span>
    </button>

    {#if open}
        <div
            id="account-menu"
            class={`absolute z-40 mt-2 w-72 max-w-[calc(100vw-2rem)] overflow-hidden rounded-xl border border-zinc-800 bg-zinc-950 shadow-2xl ${alignLeft ? 'left-0' : 'right-0'}`}
        >
            <div class="border-b border-zinc-800 px-4 py-3">
                <p class="truncate text-sm font-medium text-zinc-100">{auth.user?.name}</p>
                <p class="truncate font-mono text-[11px] text-zinc-400">{auth.user?.email}</p>
            </div>

            <div class="border-b border-zinc-800 py-1.5">
                <p class="px-4 py-1.5 font-mono text-[10px] uppercase tracking-widest text-zinc-400">Teams</p>
                <ul>
                    {#each memberships as membership (membership.id)}
                        <li>
                            <button
                                type="button"
                                onclick={() => switchTeam(membership.team_id)}
                                aria-current={membership.team_id === auth.team?.id ? 'true' : undefined}
                                class="flex w-full cursor-pointer items-center justify-between gap-3 px-4 py-2 text-left text-sm text-zinc-200 transition hover:bg-zinc-900 focus:outline-none focus-visible:bg-zinc-900"
                            >
                                <span class="truncate">{membership.team?.name}</span>
                                <span class="flex shrink-0 items-center gap-2 font-mono text-[10px] uppercase text-zinc-400">
                                    {membership.role}
                                    {#if membership.team_id === auth.team?.id}
                                        <span class="h-1.5 w-1.5 rounded-full bg-cyan-400" aria-hidden="true"></span>
                                    {/if}
                                </span>
                            </button>
                        </li>
                    {/each}
                </ul>

                {#if creating}
                    <form onsubmit={createTeam} class="px-4 pb-2 pt-1.5">
                        <label for="new-team-name" class="sr-only">New team name</label>
                        <div class="flex gap-2">
                            <!-- svelte-ignore a11y_autofocus -->
                            <input
                                id="new-team-name"
                                type="text"
                                bind:value={newTeam.name}
                                required
                                autofocus
                                placeholder="Team name"
                                class="min-w-0 flex-1 rounded-md border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-cyan-500/60 focus:outline-none"
                            />
                            <button
                                type="submit"
                                disabled={newTeam.processing}
                                class="cursor-pointer rounded-md bg-cyan-400 px-2.5 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-cyan-300 disabled:opacity-60"
                            >
                                Create
                            </button>
                        </div>
                        {#if newTeam.errors.name}
                            <p class="mt-1.5 text-xs text-rose-300">{newTeam.errors.name}</p>
                        {/if}
                    </form>
                {:else}
                    <button
                        type="button"
                        onclick={() => (creating = true)}
                        class="w-full cursor-pointer px-4 py-2 text-left text-sm text-cyan-300 transition hover:bg-zinc-900 focus:outline-none focus-visible:bg-zinc-900"
                    >
                        + New team
                    </button>
                {/if}
            </div>

            <div class="py-1.5">
                <Link
                    href="/settings"
                    class="block px-4 py-2 text-sm text-zinc-200 transition hover:bg-zinc-900 focus:outline-none focus-visible:bg-zinc-900"
                >
                    Team settings
                </Link>
                <button
                    type="button"
                    onclick={signOut}
                    class="w-full cursor-pointer px-4 py-2 text-left text-sm text-zinc-200 transition hover:bg-zinc-900 focus:outline-none focus-visible:bg-zinc-900"
                >
                    Sign out
                </button>
            </div>
        </div>
    {/if}
</div>
