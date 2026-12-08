<script lang="ts">
    import type { Snippet } from 'svelte';
    import Logo from '@/components/Logo.svelte';

    interface Props {
        title: string;
        description?: string;
        children: Snippet;
        footer?: Snippet;
    }

    let { title, description, children, footer }: Props = $props();
</script>

<div class="flex min-h-dvh flex-col items-center justify-center bg-chrome px-4 py-10">
    <a href="/" class="mb-8 flex items-center gap-2.5 text-fg" aria-label="Atom home">
        <Logo size={26} />
        <span class="text-lg font-medium tracking-[-0.02em]">Atom</span>
    </a>

    <main class="w-full max-w-sm rounded-lg border border-line bg-canvas p-6">
        <h1 class="text-lg font-medium tracking-[-0.01em]">{title}</h1>
        {#if description}
            <p class="mt-1 text-fg-muted">{description}</p>
        {/if}
        <div class="mt-6 flex flex-col gap-4">
            {@render children()}
        </div>
    </main>

    {#if footer}
        <p class="mt-5 text-fg-muted">{@render footer()}</p>
    {/if}
</div>
