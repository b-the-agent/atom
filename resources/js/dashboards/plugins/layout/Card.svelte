<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { spanStyle } from './span';

    let { props, children }: BaseComponentProps<{ title?: string; description?: string; span?: number }> = $props();
</script>

<section class="panel flex min-w-0 flex-col gap-3 p-4" style={spanStyle(props.span)}>
    {#if props.title || props.description}
        <header>
            {#if props.title}<h3 class="text-sm font-medium">{props.title}</h3>{/if}
            {#if props.description}<p class="text-xs text-fg-muted">{props.description}</p>{/if}
        </header>
    {/if}
    {@render children?.()}
</section>
