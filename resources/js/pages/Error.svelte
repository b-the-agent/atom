<script lang="ts">
    import { inertia } from '@inertiajs/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import Logo from '@/components/Logo.svelte';

    interface Props {
        status: number;
        message?: string;
    }

    let { status, message }: Props = $props();

    const fallback: Record<number, string> = {
        403: 'You do not have access to this page.',
        404: 'This page does not exist.',
        419: 'The page expired. Reload and try again.',
        500: 'The server hit an error.',
        503: 'Atom is down for maintenance.',
    };
</script>

<svelte:head>
    <title>{status} · Atom</title>
</svelte:head>

<main class="flex min-h-dvh flex-col items-center justify-center px-6 text-center">
    <Logo size={28} />
    <p class="mt-6 font-mono text-sm text-fg-muted">{status}</p>
    <h1 class="mt-1 text-xl font-medium tracking-[-0.02em]">
        {message || fallback[status] || 'Something went wrong.'}
    </h1>
    <Button data-variant="solid" class="mt-6">
        {#snippet render({ props })}
            <a {...props} href="/" use:inertia>Back to devices</a>
        {/snippet}
    </Button>
</main>
