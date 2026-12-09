<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { gaps } from './span';

    let { props, children }: BaseComponentProps<{ columns: number; gap?: string }> = $props();
</script>

<div
    class={['dashboard-grid grid', gaps[props.gap ?? 'md']].join(' ')}
    style="--columns: {Math.min(Math.max(props.columns ?? 3, 1), 6)}"
>
    {@render children?.()}
</div>

<style>
    .dashboard-grid {
        grid-template-columns: repeat(1, minmax(0, 1fr));
    }
    @media (min-width: 48rem) {
        .dashboard-grid {
            grid-template-columns: repeat(min(var(--columns), 2), minmax(0, 1fr));
        }
    }
    @media (min-width: 72rem) {
        .dashboard-grid {
            grid-template-columns: repeat(var(--columns), minmax(0, 1fr));
        }
    }
</style>
