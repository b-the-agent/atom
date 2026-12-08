<script lang="ts">
    import { inertia, router } from '@inertiajs/svelte';
    import PlusIcon from '@lucide/svelte/icons/plus';
    import { Button } from '@ui-sdk/svelte/button';
    import FleetDialog from '@/components/FleetDialog.svelte';
    import PageHeader from '@/components/PageHeader.svelte';
    import Status from '@/components/Status.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import { fleetHref, releasedCount } from '@/lib/fleets';
    import type { Fleet, FleetsProps } from '@/types/atom';

    let { fleets = [] }: FleetsProps = $props();

    let createOpen = $state(false);

    const deviceTotal = $derived(fleets.reduce((sum, f) => sum + f.device_count, 0));

    function plural(count: number, noun: string): string {
        return `${count.toLocaleString()} ${noun}${count === 1 ? '' : 's'}`;
    }

    function handleCreated(fleet: Fleet) {
        router.visit(fleetHref(fleet.name));
    }
</script>

<svelte:head>
    <title>Fleets · Atom</title>
</svelte:head>

<AppShell active="fleets" crumbs={[{ label: 'Fleets' }]}>
    <PageHeader title="Fleets">
        {#snippet meta()}
            {plural(fleets.length, 'fleet')} · {plural(deviceTotal, 'device')}
        {/snippet}
        {#snippet actions()}
            <Button data-variant="solid" onclick={() => (createOpen = true)}>
                <PlusIcon aria-hidden="true" />
                New fleet
            </Button>
        {/snippet}
    </PageHeader>

    {#if fleets.length === 0}
        <div class="panel flex flex-col items-center px-6 py-20 text-center">
            <p class="text-base font-medium">No fleets yet</p>
            <p class="mt-1 max-w-md text-fg-muted">
                A fleet groups devices that run the same firmware. Release a build to it and every device updates,
                including ones that join later.
            </p>
            <Button data-variant="solid" class="mt-5" onclick={() => (createOpen = true)}>
                <PlusIcon aria-hidden="true" />
                New fleet
            </Button>
        </div>
    {:else}
        <div class="scroll-thin overflow-x-auto">
            <table class="data-table">
                <thead>
                    <tr>
                        <th>Fleet</th>
                        <th>Platform</th>
                        <th>Devices</th>
                        <th>Released firmware</th>
                        <th>On release</th>
                    </tr>
                </thead>
                <tbody>
                    {#each fleets as fleet (fleet.id)}
                        {@const released = fleet.firmware_release}
                        {@const target = releasedCount(fleet)}
                        <tr>
                            <td class="max-w-96">
                                <a
                                    href={fleetHref(fleet.name)}
                                    use:inertia
                                    class="font-medium text-fg underline-offset-4 hover:underline"
                                >
                                    {fleet.name}
                                </a>
                                {#if fleet.description}
                                    <span class="block truncate text-xs text-fg-muted" title={fleet.description}>
                                        {fleet.description}
                                    </span>
                                {/if}
                            </td>
                            <td class="font-mono text-xs text-fg-muted">{fleet.platform || 'Any'}</td>
                            <td>
                                {#if fleet.device_count === 0}
                                    <span class="text-fg-subtle">None</span>
                                {:else}
                                    <Status tone={fleet.online_count > 0 ? 'live' : 'idle'}>
                                        {fleet.online_count} of {fleet.device_count} online
                                    </Status>
                                {/if}
                                {#if fleet.quarantined_count > 0}
                                    <Status tone="warn" class="mt-1 text-xs">
                                        {fleet.quarantined_count} in quarantine
                                    </Status>
                                {/if}
                            </td>
                            <td>
                                {#if released}
                                    <span class="font-mono text-xs">v{released.version}</span>
                                {:else}
                                    <span class="text-fg-subtle">Not released</span>
                                {/if}
                            </td>
                            <td class="text-fg-muted">
                                {#if !released || target === 0}
                                    <span class="text-fg-subtle">—</span>
                                {:else}
                                    {fleet.up_to_date_count} of {target}
                                    {#if fleet.development_count > 0}
                                        <span class="text-xs">· {fleet.development_count} in development</span>
                                    {/if}
                                {/if}
                            </td>
                        </tr>
                    {/each}
                </tbody>
            </table>
        </div>
    {/if}
</AppShell>

<FleetDialog bind:open={createOpen} onSaved={handleCreated} />
