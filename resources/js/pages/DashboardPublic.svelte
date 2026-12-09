<script lang="ts">
    import { Toast, ToastClose, ToastDescription, ToastRegion, ToastTitle } from '@ui-sdk/svelte/toast';
    import { onDestroy } from 'svelte';
    import Logo from '@/components/Logo.svelte';
    import DashboardView from '@/dashboards/DashboardView.svelte';
    import { dashboardKernel } from '@/dashboards/kernel';
    import { PublicSource } from '@/dashboards/sources.svelte';
    import { isSpec } from '@/dashboards/spec.svelte';
    import { themeStyle } from '@/dashboards/theme';
    import type { DashboardPublicProps } from '@/types/atom';

    let { dashboard, devices, events }: DashboardPublicProps = $props();

    const kernel = dashboardKernel();
    // svelte-ignore state_referenced_locally
    const spec = isSpec(dashboard.spec) ? dashboard.spec : null;
    // svelte-ignore state_referenced_locally
    const source = new PublicSource(dashboard.slug, dashboard.interactive, devices, events, spec?.state);
    onDestroy(() => source.close());

    const style = $derived(
        `${themeStyle(kernel.theme((spec as { theme?: unknown } | null)?.theme))}; font-family: var(--font-sans)`,
    );
</script>

<svelte:head>
    <title>{dashboard.name}</title>
</svelte:head>

<div class="min-h-dvh bg-canvas text-fg" {style}>
    <header class="flex items-center justify-between gap-4 border-b border-line bg-chrome px-4 py-3 sm:px-6">
        <h1 class="truncate text-base font-medium tracking-[-0.01em]">{dashboard.name}</h1>
        <a href="/" class="flex items-center gap-2 text-xs text-fg-muted hover:text-fg">
            <Logo size={16} />
            Built with Atom
        </a>
    </header>
    <main class="mx-auto max-w-7xl p-4 sm:p-6">
        <DashboardView {spec} {kernel} {source} framed={false} />
    </main>
</div>

<ToastRegion side="bottom" align="end">
    <Toast>
        <ToastTitle />
        <ToastDescription />
        <ToastClose aria-label="Dismiss" />
    </Toast>
</ToastRegion>
