<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import Status from '@/components/Status.svelte';
    import { dashboardSource } from '../../context';
    import { spanStyle } from '../layout/span';
    import Missing from './Missing.svelte';

    let { props }: BaseComponentProps<{ device: number; span?: number }> = $props();

    const source = dashboardSource();
    const device = $derived(source.devices[props.device]);
</script>

<div class="flex min-w-0 items-center justify-between gap-2" style={spanStyle(props.span)}>
    {#if !device}
        <Missing text="Pick a device" />
    {:else}
        <span class="truncate text-sm">{device.name}</span>
        <Status tone={device.online ? 'live' : 'idle'} class="text-xs">{device.online ? 'Online' : 'Offline'}</Status>
    {/if}
</div>
