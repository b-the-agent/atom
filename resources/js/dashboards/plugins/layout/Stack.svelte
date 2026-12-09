<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { gap, spanStyle } from './span';

    let { props, children }: BaseComponentProps<{ direction: string; gap?: string; span?: number }> = $props();
</script>

<div
    class={['flex min-w-0', props.direction === 'horizontal' ? 'flex-row flex-wrap items-start' : 'flex-col']}
    style={[spanStyle(props.span), gap(props.gap)].filter(Boolean).join('; ')}
>
    {@render children?.()}
</div>
