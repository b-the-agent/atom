<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { dashboardSource } from '../../context';
    import { spanStyle } from '../layout/span';
    import Missing from './Missing.svelte';

    let {
        props,
    }: BaseComponentProps<{
        device: number;
        variable: string;
        label?: string;
        unit?: string;
        decimals?: number;
        span?: number;
    }> = $props();

    const source = dashboardSource();
    const device = $derived(source.devices[props.device]);
    const value = $derived(device?.variables[props.variable]);
    const shown = $derived.by(() => {
        if (value === undefined || value === null) {
            return '—';
        }
        if (typeof value === 'number') {
            return value.toFixed(props.decimals ?? (Number.isInteger(value) ? 0 : 1));
        }
        if (typeof value === 'boolean') {
            return value ? 'On' : 'Off';
        }
        return typeof value === 'string' ? value : JSON.stringify(value);
    });
</script>

<div class="flex min-w-0 flex-col gap-1" style={spanStyle(props.span)}>
    {#if !device}
        <Missing text="Pick a device" />
    {:else}
        <span class="text-xs text-fg-muted">{props.label || props.variable || 'Value'}</span>
        <span class="truncate font-mono text-2xl" class:text-fg-muted={!device.online}>
            {shown}{#if props.unit && shown !== '—'}<span class="ms-1 text-sm text-fg-muted">{props.unit}</span>{/if}
        </span>
    {/if}
</div>
