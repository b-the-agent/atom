<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { spanStyle } from './span';

    let { props }: BaseComponentProps<{ text: string; level?: string; span?: number }> = $props();

    const tags: Record<string, string> = { '1': 'h1', '2': 'h2', '3': 'h3' };
    const sizes: Record<string, string> = { '1': 'text-xl', '2': 'text-base', '3': 'text-sm' };
</script>

<svelte:element
    this={tags[props.level ?? '2'] ?? 'h2'}
    class={['font-medium', sizes[props.level ?? '2']].join(' ')}
    style={spanStyle(props.span)}
>
    {props.text}
</svelte:element>
