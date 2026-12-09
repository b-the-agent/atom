<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import { dashboardSource } from '../../context';
    import { spanStyle } from '../layout/span';
    import Missing from './Missing.svelte';
    import OnOff from './OnOff.svelte';
    import { onOff, shown } from './state';

    let {
        props,
        on: handle,
        emit,
    }: BaseComponentProps<{
        device: number;
        variable: string;
        label?: string;
        icon?: string;
        onLabel?: string;
        offLabel?: string;
        span?: number;
    }> = $props();

    const source = dashboardSource();
    const device = $derived(source.devices[props.device]);
    const value = $derived(device?.variables[props.variable]);
    const on = $derived(onOff(value));
    const text = $derived(on === undefined ? shown(value) : on ? props.onLabel || 'On' : props.offLabel || 'Off');
    // A view-only public page shows a plain tile rather than a dimmed button.
    const pressable = $derived(handle('press').bound && source.interactive);
    const tile =
        'flex min-w-0 items-center justify-start rounded-(--radius-lg) border border-line bg-(--dash-card-bg,transparent) text-start';
</script>

<div class="min-w-0" style={spanStyle(props.span)}>
    {#if !device}
        <Missing text="Pick a device" />
    {:else if !props.variable}
        <Missing text={`Pick an on/off variable of ${device.name}`} />
    {:else if pressable}
        <Button
            data-variant="ghost"
            class={[tile, 'h-auto w-full p-3 hover:bg-hover'].join(' ')}
            disabled={!device.online}
            aria-pressed={on}
            onclick={() => emit('press')}
        >
            <OnOff {on} icon={props.icon} label={props.label || device.name} {text} detail={device.online ? undefined : 'Offline'} />
        </Button>
    {:else}
        <div class={[tile, 'p-3']}>
            <OnOff {on} icon={props.icon} label={props.label || device.name} {text} detail={device.online ? undefined : 'Offline'} />
        </div>
    {/if}
</div>
