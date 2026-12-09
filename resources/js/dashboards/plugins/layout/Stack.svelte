<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { gaps, spanStyle } from './span';

    let { props, children }: BaseComponentProps<{ direction: string; gap?: string; span?: number }> = $props();
</script>

<div
    class={['flex min-w-0', props.direction === 'horizontal' ? 'flex-row flex-wrap items-start' : 'flex-col', gaps[props.gap ?? 'md']].join(' ')}
    style={spanStyle(props.span)}
>
    {@render children?.()}
</div>
