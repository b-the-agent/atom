<script lang="ts">
    import type { Snippet } from 'svelte';

    interface Props {
        title: string;
        meta?: Snippet;
        actions?: Snippet;
    }

    let { title, meta, actions }: Props = $props();
</script>

<div class="mb-5 flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
    <div class="min-w-0">
        <h1 class="truncate text-xl font-medium tracking-[-0.02em] text-fg">{title}</h1>
        {#if meta}
            <p class="mt-1 text-sm text-fg-muted">{@render meta()}</p>
        {/if}
    </div>
    {#if actions}
        <div class="flex flex-wrap items-center gap-2">
            {@render actions()}
        </div>
    {/if}
</div>
