<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { gap } from './span';

    let { props, children }: BaseComponentProps<{ columns: number; gap?: string }> = $props();
</script>

<div class="grid grid-cols-1 md:grid-cols-[repeat(min(var(--columns),2),minmax(0,1fr))] min-[72rem]:grid-cols-[repeat(var(--columns),minmax(0,1fr))]" style="--columns: {Math.min(Math.max(props.columns ?? 3, 1), 6)}; {gap(props.gap)}">
    {@render children?.()}
</div>

