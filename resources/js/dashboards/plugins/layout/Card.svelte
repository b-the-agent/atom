<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { space, spanStyle } from './span';

    let { props, children }: BaseComponentProps<{ title?: string; description?: string; span?: number }> = $props();
</script>

<section
    class="dashboard-card flex min-w-0 flex-col"
    style={[spanStyle(props.span), `gap: ${space(3)}`, `padding: ${space(4)}`].filter(Boolean).join('; ')}
>
    {#if props.title || props.description}
        <header>
            {#if props.title}<h3 class="text-sm font-medium">{props.title}</h3>{/if}
            {#if props.description}<p class="text-xs text-fg-muted">{props.description}</p>{/if}
        </header>
    {/if}
    {@render children?.()}
</section>

<style>
    .dashboard-card {
        border: 1px solid var(--dash-card-border, var(--color-line));
        border-radius: var(--radius-lg);
        background: var(--dash-card-bg, transparent);
    }
</style>
