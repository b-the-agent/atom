<script lang="ts">
    interface Props {
        /** Oldest first. */
        values: number[];
        label: string;
        class?: string;
    }

    let { values, label, class: className = '' }: Props = $props();

    const width = 120;
    const height = 32;

    const points = $derived.by(() => {
        if (values.length === 0) {
            return [];
        }
        const min = Math.min(...values);
        const max = Math.max(...values);
        const span = max - min || 1;
        const step = values.length > 1 ? width / (values.length - 1) : 0;
        return values.map((value, index) => ({
            x: values.length > 1 ? index * step : width / 2,
            y: height - 2 - ((value - min) / span) * (height - 4),
        }));
    });

    const last = $derived(points.at(-1));
</script>

<svg
    viewBox={`0 0 ${width} ${height}`}
    preserveAspectRatio="none"
    role="img"
    aria-label={label}
    class={['h-8 w-full overflow-visible text-fg-muted', className]}
>
    {#if points.length > 1}
        <polyline
            points={points.map((p) => `${p.x},${p.y}`).join(' ')}
            fill="none"
            stroke="currentColor"
            stroke-width="1.25"
            stroke-linejoin="round"
            vector-effect="non-scaling-stroke"
        />
    {/if}
    {#if last}
        <line
            x1={last.x}
            x2={last.x}
            y1={last.y}
            y2={last.y}
            stroke="var(--color-fg)"
            stroke-width="4"
            stroke-linecap="round"
            vector-effect="non-scaling-stroke"
        />
    {/if}
</svg>
