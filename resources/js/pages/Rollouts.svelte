<script lang="ts">
    import { inertia, router } from '@inertiajs/svelte';
    import PlusIcon from '@lucide/svelte/icons/plus';
    import { Button } from '@ui-sdk/svelte/button';
    import NewRolloutDialog from '@/components/NewRolloutDialog.svelte';
    import PageHeader from '@/components/PageHeader.svelte';
    import Status from '@/components/Status.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import { listRollouts } from '@/lib/api';
    import { formatRelativeTime } from '@/lib/format';
    import { currentWave, isFinished, rolloutTone, statusLabel } from '@/lib/rollouts';
    import { TelemetrySocket } from '@/lib/ws';
    import type { ConnectionState, Rollout, RolloutsProps } from '@/types/atom';

    let { rollouts = [], releases = [], devices = [], fleets = [] }: RolloutsProps = $props();

    let liveRollouts = $state<Rollout[]>([]);
    let connectionState = $state<ConnectionState>('disconnected');
    let newOpen = $state(false);

    $effect(() => {
        liveRollouts = rollouts.map((r) => ({ ...r }));
    });

    async function refresh() {
        try {
            liveRollouts = (await listRollouts()).rollouts ?? [];
        } catch {
            // The next rollout event or page load tries again.
        }
    }

    $effect(() => {
        const ws = new TelemetrySocket({
            prefix: 'rollout/',
            onStateChange: (state) => (connectionState = state),
            onEvent: () => void refresh(),
        });
        ws.connect();
        return () => ws.close();
    });

    const attention = $derived(liveRollouts.filter((r) => r.status === 'waiting' || r.status === 'halted').length);
    const active = $derived(liveRollouts.filter((r) => !isFinished(r)).length);

    function waveSummary(rollout: Rollout): string {
        const total = rollout.waves?.length ?? 0;
        if (rollout.status === 'completed') {
            return `All ${total} done`;
        }
        const wave = currentWave(rollout);
        return wave ? `${Math.min(rollout.current_wave + 1, total)} of ${total} · ${wave.name}` : '—';
    }
</script>

<svelte:head>
    <title>Rollouts · Atom</title>
</svelte:head>

<AppShell active="rollouts" crumbs={[{ label: 'Rollouts' }]} {connectionState}>
    <PageHeader title="Rollouts">
        {#snippet meta()}
            {liveRollouts.length} {liveRollouts.length === 1 ? 'rollout' : 'rollouts'} · {active} open
            {#if attention > 0}
                · <span class="text-warn">{attention} need{attention === 1 ? 's' : ''} you</span>
            {/if}
        {/snippet}
        {#snippet actions()}
            <Button data-variant="solid" onclick={() => (newOpen = true)} disabled={releases.length === 0} focusableWhenDisabled>
                <PlusIcon aria-hidden="true" />
                New rollout
            </Button>
        {/snippet}
    </PageHeader>

    {#if liveRollouts.length === 0}
        <div class="panel flex flex-col items-center px-6 py-20 text-center">
            <p class="text-base font-medium">No rollouts yet</p>
            <p class="mt-1 max-w-md text-fg-muted">
                A rollout offers a release to a fleet in waves, such as a canary tag first and the rest of the fleet
                after it passes its checks.
                {#if releases.length === 0}
                    Upload a release from <a href="/#firmware" use:inertia class="text-fg underline underline-offset-4">Firmware</a> first.
                {/if}
            </p>
            {#if releases.length > 0}
                <Button data-variant="solid" class="mt-5" onclick={() => (newOpen = true)}>
                    <PlusIcon aria-hidden="true" />
                    New rollout
                </Button>
            {/if}
        </div>
    {:else}
        <div class="scroll-thin overflow-x-auto">
            <table class="data-table">
                <thead>
                    <tr>
                        <th>Release</th>
                        <th>Fleet</th>
                        <th>Status</th>
                        <th>Current wave</th>
                        <th>Created by</th>
                        <th>Started</th>
                        <th>ID</th>
                    </tr>
                </thead>
                <tbody>
                    {#each liveRollouts as rollout (rollout.id)}
                        <tr>
                            <td>
                                <a
                                    href={`/rollouts/${rollout.id}`}
                                    use:inertia
                                    class="font-mono font-medium text-fg underline-offset-4 hover:underline"
                                >
                                    v{rollout.release_version ?? '?'}
                                </a>
                            </td>
                            <td>{rollout.fleet || 'default'}</td>
                            <td>
                                <Status tone={rolloutTone(rollout.status)}>{statusLabel(rollout.status)}</Status>
                            </td>
                            <td class="max-w-72 truncate text-fg-muted" title={rollout.halted_reason || undefined}>
                                {waveSummary(rollout)}
                            </td>
                            <td class="text-fg-muted">{rollout.created_by || '—'}</td>
                            <td class="text-fg-muted" title={rollout.created_at}>{formatRelativeTime(rollout.created_at)}</td>
                            <td class="font-mono text-xs text-fg-muted">{rollout.uid}</td>
                        </tr>
                    {/each}
                </tbody>
            </table>
        </div>
    {/if}
</AppShell>

<NewRolloutDialog
    bind:open={newOpen}
    {releases}
    {devices}
    {fleets}
    onCreated={(rollout) => router.visit(`/rollouts/${rollout.id}`)}
/>
