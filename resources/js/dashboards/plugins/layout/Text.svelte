<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { spanStyle } from './span';

    let { props }: BaseComponentProps<{ text: string; tone?: string; span?: number }> = $props();
</script>

<p class={['text-sm', props.tone === 'muted' ? 'text-fg-muted' : ''].join(' ')} style={spanStyle(props.span)}>
    {props.text}
</p>
