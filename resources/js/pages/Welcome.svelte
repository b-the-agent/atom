<script lang="ts">
    import { inertia } from '@inertiajs/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import Logo from '@/components/Logo.svelte';

    interface Props {
        laravelVersion: string;
    }

    let { laravelVersion }: Props = $props();
</script>

<svelte:head>
    <title>Atom</title>
</svelte:head>

<main class="flex min-h-dvh flex-col items-center justify-center px-6 text-center">
    <Logo size={32} />
    <h1 class="mt-6 text-xl font-medium tracking-[-0.02em]">Atom</h1>
    <p class="mt-2 max-w-sm text-fg-muted">
        A self-hosted device cloud: presence, events, remote functions and over-the-air firmware.
    </p>
    <Button data-variant="solid" class="mt-6">
        {#snippet render({ props })}
            <a {...props} href="/" use:inertia>Open the console</a>
        {/snippet}
    </Button>
    <p class="mt-10 font-mono text-xs text-fg-subtle">Laravel for Go {laravelVersion}</p>
</main>
