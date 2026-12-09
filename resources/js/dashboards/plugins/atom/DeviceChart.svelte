<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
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
    const live = $derived(device?.variables[props.variable]);
    const isBool = $derived(typeof live === 'boolean');
    const current = $derived(
        typeof live === 'number' ? live : typeof live === 'boolean' ? (live ? 1 : 0) : undefined,
    );

    let history = $state<VariableHistory | null>(null);
    let failed = $state(false);
    let now = $state(Date.now());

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
                        now = Date.now();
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

    // Atom records a sample when a value changes, so each value holds until
    // the next one, and the latest holds until now.
    const steps = $derived.by(() => {
        if (!history) {
            return [];
        }
        // Each bucket's average sits at the bucket's middle; the value held
        // when the window began sits at its start.
        const pts = history.points.map((p) => ({ t: p.t === history!.from ? p.t : p.t + history!.step / 2, v: p.v }));
        // No change in the window means the value held the whole time.
        if (pts.length === 0 && current !== undefined) {
            pts.push({ t: history.from, v: current });
        }
        const end = Math.max(now, history.from + history.step * 60);
        if (current !== undefined) {
            pts.push({ t: end, v: current });
        } else if (pts.length) {
            pts.push({ t: end, v: pts[pts.length - 1].v });
        }
        return pts;
    });

    // Start where the value is first known: the window's start, or a newer first sample.
    const to = $derived(steps.at(-1)?.t ?? now);
    const from = $derived(steps[0]?.t ?? now);
    const domain = $derived.by((): [number, number] => {
        if (isBool) {
            return [0, 1];
        }
        const vs = steps.map((p) => p.v);
        const lo = Math.min(...vs);
        const hi = Math.max(...vs);
        // A flat series sits mid-height instead of on an edge.
        const pad = hi === lo ? Math.max(Math.abs(hi) * 0.1, 1) : (hi - lo) * 0.12;
        return [lo - pad, hi + pad];
    });

    const height = 96;
    let width = $state(320);
    let hoverX = $state<number | null>(null);

    const x = (t: number) => ((t - from) / Math.max(to - from, 1)) * width;
    const y = (v: number) => 4 + (height - 8) * (1 - (v - domain[0]) / (domain[1] - domain[0] || 1));

    const line = $derived(
        steps
            .map((p, i) => {
                const px = x(p.t).toFixed(1);
                const py = y(p.v).toFixed(1);
                if (i === 0) {
                    return `M${px},${py}`;
                }
                // Readings are bucket averages, so join them; on/off holds until it flips.
                return isBool ? `H${px}V${py}` : `L${px},${py}`;
            })
            .join(''),
    );
    const area = $derived(
        steps.length ? `${line}V${height}H${x(steps[0].t).toFixed(1)}Z` : '',
    );

    const hovered = $derived.by(() => {
        if (hoverX === null || !steps.length) {
            return undefined;
        }
        const t = from + (hoverX / width) * (to - from);
        let found = steps[0];
        for (const p of steps) {
            if (p.t <= t) {
                found = p;
            }
        }
        return t < steps[0].t ? undefined : { t, v: found.v };
    });

    function format(v: number | undefined): string {
        if (v === undefined) {
            return '—';
        }
        if (isBool) {
            return v >= 0.5 ? 'On' : 'Off';
        }
        return Number.isInteger(v) ? String(v) : v.toFixed(1);
    }

    function time(t: number): string {
        const d = new Date(t);
        return (props.hours ?? 24) > 24
            ? d.toLocaleString([], { weekday: 'short', hour: 'numeric', minute: '2-digit' })
            : d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
    }

    function move(event: PointerEvent) {
        const rect = (event.currentTarget as SVGElement).getBoundingClientRect();
        hoverX = Math.min(Math.max(event.clientX - rect.left, 0), rect.width);
    }
</script>

<div class="flex min-w-0 flex-col gap-2" style={spanStyle(props.span)}>
    {#if !device || !props.variable}
        <Missing text="Pick a device and variable" />
    {:else}
        <div class="flex items-end justify-between gap-3">
            <div class="min-w-0">
                <p class="truncate text-xs text-fg-muted">{props.label || props.variable}</p>
                <p class="font-mono text-xl tabular-nums" class:text-fg-muted={!device.online}>
                    {format(hovered?.v ?? current)}{#if props.unit && !isBool && (hovered?.v ?? current) !== undefined}<span
                            class="ms-1 text-xs text-fg-muted">{props.unit}</span
                        >{/if}
                </p>
            </div>
            <span class="shrink-0 font-mono text-xs text-fg-subtle">
                {hovered ? time(hovered.t) : `last ${props.hours ?? 24}h`}
            </span>
        </div>

        <figure class="relative" bind:clientWidth={width}>
            {#if failed}
                <Missing text="History is unavailable" />
            {:else if history && steps.length === 0}
                <Missing text={current === undefined ? 'Only numbers and on/off values can be charted' : 'No readings yet'} />
            {:else if history}
                <svg
                    {width}
                    {height}
                    role="img"
                    aria-label={`${props.label || props.variable} over the last ${props.hours ?? 24} hours`}
                    class="block overflow-visible"
                    onpointermove={move}
                    onpointerleave={() => (hoverX = null)}
                >
                    <path d={area} style="fill: var(--color-accent, var(--color-fg)); fill-opacity: 0.08" />
                    <path
                        d={line}
                        fill="none"
                        style="stroke: var(--color-accent, var(--color-fg))"
                        stroke-width="1.5"
                        stroke-linejoin="round"
                    />
                    {#if hovered}
                        <line x1={hoverX} x2={hoverX} y1="0" y2={height} class="stroke-line-strong" />
                        <circle cx={hoverX} cy={y(hovered.v)} r="3" style="fill: var(--color-accent, var(--color-fg))" />
                    {/if}
                </svg>
                <figcaption class="mt-1 flex justify-between font-mono text-[11px] text-fg-subtle tabular-nums">
                    <span>{time(from)}</span>
                    <span>now</span>
                </figcaption>
            {:else}
                <div style="height: {height + 18}px"></div>
            {/if}
        </figure>
    {/if}
</div>
