<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import DeviceControls from '@/components/DeviceControls.svelte';
    import { dashboardSource } from '../../context';
    import { spanStyle } from '../layout/span';
    import Missing from './Missing.svelte';

    let { props }: BaseComponentProps<{ device: number; component: string; span?: number }> = $props();

    const source = dashboardSource();
    const device = $derived(source.devices[props.device]);
    const part = $derived(device?.components.find((c) => c.name === props.component));
</script>

<div class="min-w-0" style={spanStyle(props.span)}>
    {#if !device}
        <Missing text="Pick a device" />
    {:else if !part}
        <Missing text={props.component ? `${device.name} has no ${props.component}` : 'Pick a component'} />
    {:else}
        <DeviceControls
            bare
            components={[part]}
            variables={device.variables}
            online={device.online && source.interactive}
            onCall={(fn, arg) => source.callFunction(device.id, fn, arg)}
        />
    {/if}
</div>
