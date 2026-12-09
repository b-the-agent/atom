<script lang="ts">
    import { inertia, router } from '@inertiajs/svelte';
    import PlusIcon from '@lucide/svelte/icons/plus';
    import { Button } from '@ui-sdk/svelte/button';
    import { toast } from '@ui-sdk/svelte/toast';
    import PageHeader from '@/components/PageHeader.svelte';
    import { emptySpec } from '@/dashboards/spec.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import { createDashboard } from '@/lib/api';
    import { formatRelativeTime } from '@/lib/format';
    import type { DashboardsProps } from '@/types/atom';

    let { dashboards = [] }: DashboardsProps = $props();

    let creating = $state(false);

    async function create() {
        creating = true;
        try {
            const dashboard = await createDashboard({ name: 'New dashboard', spec: emptySpec() });
            router.visit(`/dashboards/${dashboard.id}?edit=1`);
        } catch (err) {
            toast.error(err instanceof Error ? err.message : 'The dashboard could not be created.');
            creating = false;
        }
    }

    function widgetCount(spec: (typeof dashboards)[number]['spec']): number {
        return Math.max(0, Object.keys((spec as { elements?: object }).elements ?? {}).length - 1);
    }
</script>

<svelte:head>
    <title>Dashboards · Atom</title>
</svelte:head>

<AppShell active="dashboards" crumbs={[{ label: 'Dashboards' }]}>
    <PageHeader title="Dashboards">
        {#snippet meta()}
            Controls and charts for your devices, built by dragging widgets or by an agent.
        {/snippet}
        {#snippet actions()}
            <Button data-variant="solid" disabled={creating} onclick={create}>
                <PlusIcon aria-hidden="true" />
                New dashboard
            </Button>
        {/snippet}
    </PageHeader>

    {#if dashboards.length === 0}
        <div class="panel flex flex-col items-center px-6 py-20 text-center">
            <p class="text-base font-medium">No dashboards yet</p>
            <p class="mt-1 max-w-md text-fg-muted">
                Lay out switches, readings and charts for your devices, then keep it in the console or publish it at its
                own address.
            </p>
            <Button data-variant="solid" class="mt-5" disabled={creating} onclick={create}>
                <PlusIcon aria-hidden="true" />
                New dashboard
            </Button>
        </div>
    {:else}
        <div class="scroll-thin overflow-x-auto">
            <table class="data-table">
                <thead>
                    <tr>
                        <th>Dashboard</th>
                        <th>Widgets</th>
                        <th>Published</th>
                        <th>Updated</th>
                    </tr>
                </thead>
                <tbody>
                    {#each dashboards as dashboard (dashboard.id)}
                        <tr>
                            <td>
                                <a
                                    href={`/dashboards/${dashboard.id}`}
                                    use:inertia
                                    class="font-medium text-fg underline-offset-4 hover:underline"
                                >
                                    {dashboard.name}
                                </a>
                            </td>
                            <td class="font-mono">{widgetCount(dashboard.spec)}</td>
                            <td class="font-mono text-fg-muted">
                                {dashboard.public && dashboard.slug ? `/d/${dashboard.slug}` : 'No'}
                            </td>
                            <td class="font-mono text-fg-muted">{formatRelativeTime(dashboard.updated_at)}</td>
                        </tr>
                    {/each}
                </tbody>
            </table>
        </div>
    {/if}
</AppShell>
