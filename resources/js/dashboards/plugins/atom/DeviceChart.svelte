<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import TelemetryChart from '@/components/TelemetryChart.svelte';
    import { dashboardSource } from '../../context';
    import type { VariableHistory } from '../../types';
    import { spanStyle } from '../layout/span';
    import Missing from './Missing.svelte';

    let {
        props,
    }: BaseComponentProps<{
        device: number;
        variable: string;
        hours: number;
        label?: string;
        unit?: string;
        span?: number;
    }> = $props();

    const source = dashboardSource();
    const device = $derived(source.devices[props.device]);
    let history = $state<VariableHistory | null>(null);
    let failed = $state(false);

    // Reload when the chart's target changes and once a minute, since samples arrive at most every 10 s.
    $effect(() => {
        const { device: id, variable, hours } = props;
        if (!id || !variable) {
            return;
        }
        let stopped = false;
        const load = () =>
            source
                .history(id, variable, Math.min(Math.max(hours ?? 24, 1), 168))
                .then((h) => {
                    if (!stopped) {
                        history = h;
                        failed = false;
                    }
                })
                .catch(() => {
                    failed = true;
                });
        void load();
        const timer = setInterval(load, 60_000);
        return () => {
            stopped = true;
            clearInterval(timer);
        };
    });

    function format(v: number): string {
        const shown = Number.isInteger(v) ? String(v) : v.toFixed(1);
        return props.unit ? `${shown} ${props.unit}` : shown;
    }
</script>

<div class="flex min-w-0 flex-col gap-1" style={spanStyle(props.span)}>
    {#if !device || !props.variable}
        <Missing text="Pick a device and variable" />
    {:else}
        <div class="flex items-baseline justify-between gap-2">
            <span class="text-xs text-fg-muted">{props.label || props.variable}</span>
            <span class="font-mono text-xs text-fg-muted">{props.hours ?? 24}h</span>
        </div>
        {#if failed}
            <Missing text="History is unavailable" />
        {:else if history && history.points.length > 0}
            <TelemetryChart
                label={`${props.label || props.variable} over ${props.hours}h`}
                points={history.points}
                from={history.from}
                step={history.step}
                {format}
            />
        {:else if history}
            <Missing text="No readings yet" />
        {/if}
    {/if}
</div>
