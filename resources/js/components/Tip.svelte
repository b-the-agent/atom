<script lang="ts">
    import type { Snippet } from 'svelte';
    import { Tooltip, TooltipContent, TooltipTrigger } from '@ui-sdk/svelte/tooltip';

    interface Props {
        label: string;
        side?: 'top' | 'right' | 'bottom' | 'left';
        trigger: Snippet<[Record<string, unknown>]>;
    }

    let { label, side = 'top', trigger }: Props = $props();
</script>

<Tooltip delay={300} type="label">
    <TooltipTrigger>
        {#snippet render({ props })}
            {@render trigger(props)}
        {/snippet}
    </TooltipTrigger>
    <TooltipContent {side} sideOffset={6}>{label}</TooltipContent>
</Tooltip>
