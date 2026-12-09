<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import { dashboardSource } from '../../context';

    let { props, emit }: BaseComponentProps<{ label: string; variant?: string }> = $props();

    const source = dashboardSource();
</script>

<Button data-variant={props.variant ?? 'outline'} disabled={!source.interactive} onclick={() => emit('press')}>
    {props.label}
</Button>
