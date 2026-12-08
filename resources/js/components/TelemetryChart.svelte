<script lang="ts">
    interface Props {
        label: string;
        points: { t: number; v: number }[];
        from: number;
        step: number;
        format: (v: number) => string;
    }

    let { label, points, from, step, format }: Props = $props();

    const slots = 60;
    const height = 72;
    let width = $state(300);
    let hover = $state<number | null>(null);

    const min = $derived(Math.min(...points.map((p) => p.v)));
    const max = $derived(Math.max(...points.map((p) => p.v)));
    const x = (t: number) => ((t - from) / step + 0.5) * (width / slots);
    const y = (v: number) => 6 + (height - 12) * (max === min ? 0.5 : 1 - (v - min) / (max - min));
    const path = $derived(points.map((p, i) => `${i ? 'L' : 'M'}${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join(''));
    const hovered = $derived(hover === null ? undefined : points.find((p) => Math.round((p.t - from) / step) === hover));

    function move(event: PointerEvent) {
        const rect = (event.currentTarget as SVGElement).getBoundingClientRect();
        const i = Math.floor(((event.clientX - rect.left) / rect.width) * slots);
        hover = i >= 0 && i < slots ? i : null;
    }
</script>

<figure class="relative" bind:clientWidth={width}>
    <svg
        {width}
        {height}
        role="img"
        aria-label={label}
        class="block"
        onpointermove={move}
        onpointerleave={() => (hover = null)}
    >
        <line x1="0" x2={width} y1={height - 0.5} y2={height - 0.5} class="stroke-line" />
        {#if hover !== null}
            <rect x={hover * (width / slots)} y="0" width={width / slots} {height} class="fill-hover" />
        {/if}
        {#if points.length === 1}
            <circle cx={x(points[0].t)} cy={y(points[0].v)} r="2" class="fill-signal" />
        {:else}
            <path d={path} fill="none" class="stroke-signal" stroke-width="1.5" stroke-linejoin="round" />
        {/if}
    </svg>
    <figcaption class="mt-1 flex justify-between font-mono text-[11px] text-fg-subtle tabular-nums">
        {#if hovered}
            <span>{new Date(hovered.t).toLocaleTimeString()}</span>
            <span class="text-fg">{format(hovered.v)}</span>
        {:else}
            <span>min {format(min)}</span>
            <span>max {format(max)}</span>
        {/if}
    </figcaption>
</figure>
