<script lang="ts">
    import TelemetryChart from '@/components/TelemetryChart.svelte';
    import { getDeviceTelemetry } from '@/lib/api';
    import { formatBytes, formatEventTime, formatRelativeTime } from '@/lib/format';
    import type { DeviceSpan, DeviceTelemetry, TelemetryChannel } from '@/types/deviceos';

    interface Props {
        deviceId: number;
    }

    let { deviceId }: Props = $props();

    let minutes = $state<15 | 60>(15);
    let data = $state<DeviceTelemetry | null>(null);
    let error = $state<string | null>(null);
    let openSpan = $state<number | null>(null);

    $effect(() => {
        const id = deviceId;
        const range = minutes;
        let stopped = false;
        let timer: ReturnType<typeof setTimeout> | undefined;
        // Devices send a frame every few seconds, so polling keeps up without another socket. The
        // hour view's buckets are a minute wide, so it polls less often.
        // The next poll waits for this one, so a slow server never gets a pile of requests.
        const load = async () => {
            if (!document.hidden) {
                try {
                    const next = await getDeviceTelemetry(id, range);
                    if (!stopped) {
                        data = next;
                        error = null;
                    }
                } catch (err) {
                    if (!stopped) {
                        error = err instanceof Error ? err.message : 'Telemetry did not load.';
                    }
                }
            }
            if (!stopped) {
                timer = setTimeout(load, range === 15 ? 3000 : 10000);
            }
        };
        void load();
        return () => {
            stopped = true;
            clearTimeout(timer);
        };
    });

    const ms = (v: number) =>
        v >= 86_400_000
            ? `${(v / 86_400_000).toFixed(1)} d`
            : v >= 3_600_000
              ? `${(v / 3_600_000).toFixed(1)} h`
              : v >= 60_000
                ? `${(v / 60_000).toFixed(1)} min`
                : v >= 1000
                  ? `${(v / 1000).toFixed(2)} s`
                  : `${v >= 10 ? v.toFixed(0) : v.toFixed(1)} ms`;
    const plain = (v: number) => (Math.abs(v) >= 100 ? v.toFixed(0) : Number(v.toPrecision(3)).toString());
    const hz = (v: number) =>
        v >= 1e6 ? `${(v / 1e6).toFixed(1)} MHz` : v >= 1e3 ? `${(v / 1e3).toFixed(1)} kHz` : `${plain(v)} Hz`;
    const formats: Record<string, (v: number) => string> = {
        'sys.heap_free': formatBytes,
        'sys.heap_min': formatBytes,
        'sys.uptime_s': (v) => ms(v * 1000),
        'sys.loop_max_ms': ms,
        'sys.rssi': (v) => `${Math.round(v)} dBm`,
    };
    const formatOf = (name: string) => formats[name] ?? plain;

    const channels = $derived(data?.channels ?? []);
    const spans = $derived(data?.spans ?? []);
    const logs = $derived(data?.logs ?? []);
    const lastReport = $derived(Math.max(0, ...channels.map((c) => c.latest?.time ?? 0)));
    const failedSpans = $derived(spans.filter((s) => s.status === 'error').length);

    // The sketch's own channels first, then the SDK's sys channel. scope()'s io pins get their own panel.
    const charts = $derived(
        channels
            .filter((c) => !c.name.startsWith('io.'))
            .sort(
                (a, b) =>
                    Number(a.name.startsWith('sys.')) - Number(b.name.startsWith('sys.')) ||
                    a.name.localeCompare(b.name),
            ),
    );

    type Pin = { pin: number; level?: TelemetryChannel; hz?: TelemetryChannel };
    const pins = $derived.by(() => {
        const byPin = new Map<number, Pin>();
        for (const c of channels) {
            const m = /^io\.gpio(\d+)(_hz)?$/.exec(c.name);
            if (!m) {
                continue;
            }
            const pin = byPin.get(Number(m[1])) ?? { pin: Number(m[1]) };
            if (m[2]) {
                pin.hz = c;
            } else {
                pin.level = c;
            }
            byPin.set(pin.pin, pin);
        }
        return [...byPin.values()].sort((a, b) => a.pin - b.pin);
    });

    // Each bucket's share of samples that were high, from 0 to 1; a bucket with no row stays empty.
    function strip(c: TelemetryChannel | undefined): (number | undefined)[] {
        const out: (number | undefined)[] = Array.from({ length: 60 });
        for (const p of c?.points ?? []) {
            out[Math.min(59, Math.round((p.t - (data?.from ?? 0)) / (data?.step ?? 1)))] = p.v;
        }
        return out;
    }

    const longest = $derived(Math.max(1, ...spans.map((s) => s.duration_ms)));
    const logsOf = (span: DeviceSpan) => logs.filter((l) => l.span_id === span.span_id);

    const levelClass: Record<string, string> = {
        error: 'text-danger',
        warn: 'text-warn',
        info: 'text-fg',
        debug: 'text-fg-subtle',
    };
</script>

<div class="flex flex-col gap-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
        <p class="max-w-2xl text-fg-muted">
            Logs, spans, sensor readings, and GPIO activity the firmware SDK reports. Atom keeps logs and spans for 7
            days and readings for 24 hours.
        </p>
        <div class="flex rounded-md border border-line p-0.5" role="group" aria-label="Chart range">
            {#each [15, 60] as const as option (option)}
                <button
                    type="button"
                    aria-pressed={minutes === option}
                    class={[
                        'cursor-pointer rounded px-2.5 py-1 text-xs',
                        minutes === option ? 'bg-raised text-fg' : 'text-fg-muted hover:text-fg',
                    ]}
                    onclick={() => (minutes = option)}
                >
                    {option === 15 ? '15 min' : '1 hour'}
                </button>
            {/each}
        </div>
    </div>

    {#if error}
        <p role="alert" class="text-xs text-danger">{error}</p>
    {/if}

    {#if data && channels.length === 0 && spans.length === 0 && logs.length === 0}
        <div class="panel px-6 py-12 text-center">
            <p class="text-base font-medium">No telemetry yet</p>
            <p class="mx-auto mt-1 max-w-md text-fg-muted">
                Devices on the current firmware SDK report Wi-Fi and cloud connects, function calls, updates, and
                health by default. Add <code class="font-mono text-xs">device.scope()</code> to watch its GPIO pins.
            </p>
        </div>
    {:else if data}
        <p class="font-mono text-xs text-fg-muted tabular-nums">
            Last report {lastReport ? formatRelativeTime(new Date(lastReport).toISOString()) : 'never'} ·
            <span class={failedSpans > 0 ? 'text-danger' : ''}>{failedSpans} of {spans.length} spans failed</span>
        </p>

        {#if charts.length > 0}
            <div class="grid gap-4 sm:grid-cols-2 2xl:grid-cols-3">
                {#each charts as c (c.name)}
                    <section class="panel min-w-0 p-3" aria-label={c.name}>
                        <div class="mb-2 flex items-baseline justify-between gap-3">
                            <h3 class="truncate font-mono text-xs">{c.name}</h3>
                            <span class="font-mono text-xs tabular-nums">
                                {c.latest ? formatOf(c.name)(c.latest.value) : '–'}
                            </span>
                        </div>
                        <TelemetryChart
                            label={`${c.name} over time`}
                            points={c.points}
                            from={data.from}
                            step={data.step}
                            format={formatOf(c.name)}
                        />
                    </section>
                {/each}
            </div>
        {/if}

        {#if pins.length > 0}
            <section class="panel" aria-labelledby="scope-heading">
                <div class="flex flex-wrap items-baseline justify-between gap-2 border-b border-line px-4 py-3">
                    <h3 id="scope-heading" class="panel-title">GPIO scope</h3>
                    <span class="text-xs text-fg-subtle">bar height is the share of samples that were high</span>
                </div>
                <ul>
                    {#each pins as p (p.pin)}
                        {@const level = p.level?.latest?.value}
                        <li class="flex items-center gap-4 border-b border-line px-4 py-1.5 last:border-b-0">
                            <span class="w-16 shrink-0 font-mono text-xs">GPIO {p.pin}</span>
                            <svg
                                viewBox="0 0 60 10"
                                preserveAspectRatio="none"
                                class="h-5 min-w-0 flex-1"
                                role="img"
                                aria-label={`GPIO ${p.pin} level over time`}
                            >
                                {#each strip(p.level) as v, i (i)}
                                    {#if v !== undefined}
                                        <rect
                                            x={i}
                                            width="0.9"
                                            y={10 - Math.max(0.6, v * 10)}
                                            height={Math.max(0.6, v * 10)}
                                            class={v > 0 ? 'fill-signal/70' : 'fill-fg-subtle/30'}
                                        />
                                    {/if}
                                {/each}
                            </svg>
                            <span class={['w-10 text-end font-mono text-xs', level !== undefined && level >= 0.5 ? 'text-signal' : 'text-fg-muted']}>
                                {level === undefined ? '–' : level >= 0.5 ? 'high' : 'low'}
                            </span>
                            <span class="w-20 text-end font-mono text-xs text-fg-muted">
                                {p.hz?.latest ? hz(p.hz.latest.value) : '–'}
                            </span>
                        </li>
                    {/each}
                </ul>
            </section>
        {/if}

        <div class="grid items-start gap-6 2xl:grid-cols-2">
            <section class="panel min-w-0" aria-labelledby="spans-heading">
                <div class="flex items-baseline justify-between gap-2 border-b border-line px-4 py-3">
                    <h3 id="spans-heading" class="panel-title">Spans</h3>
                    <span class="text-xs text-fg-subtle">newest first · select one for its logs</span>
                </div>
                <ul class="scroll-thin max-h-[28rem] overflow-y-auto">
                    {#each spans as s (s.id)}
                        <li class="border-b border-line last:border-b-0">
                            <button
                                type="button"
                                aria-expanded={openSpan === s.id}
                                class="grid w-full cursor-pointer grid-cols-[5.5rem_minmax(0,1fr)_5rem] items-center gap-3 px-4 py-1.5 text-start hover:bg-raised"
                                onclick={() => (openSpan = openSpan === s.id ? null : s.id)}
                            >
                                <span class="font-mono text-xs text-fg-subtle tabular-nums">
                                    {formatEventTime(s.started_at).slice(0, 8)}
                                </span>
                                <span class="flex min-w-0 items-center gap-2">
                                    <span
                                        class={[
                                            'size-2 shrink-0 rounded-full',
                                            s.status === 'error' ? 'bg-danger' : 'bg-signal',
                                        ]}
                                    ></span>
                                    <span class="truncate font-mono text-xs">
                                        {s.name}{#if s.message}<span class="text-fg-muted"> · {s.message}</span>{/if}
                                    </span>
                                </span>
                                <span class="flex flex-col items-end gap-1">
                                    <span class="font-mono text-xs tabular-nums">{ms(s.duration_ms)}</span>
                                    <span class="h-0.5 w-full rounded bg-line">
                                        <span
                                            class={['block h-full rounded', s.status === 'error' ? 'bg-danger' : 'bg-signal']}
                                            style:width="{Math.max(2, (s.duration_ms / longest) * 100)}%"
                                        ></span>
                                    </span>
                                </span>
                            </button>
                            {#if openSpan === s.id}
                                <div class="flex flex-col gap-2 bg-raised px-4 py-3 text-xs">
                                    <p class="font-mono break-all text-fg-subtle">
                                        trace {s.trace_id} · span {s.span_id}{s.parent_id ? ` · parent ${s.parent_id}` : ''}
                                    </p>
                                    {#if s.attrs && Object.keys(s.attrs).length > 0}
                                        <dl class="grid grid-cols-[minmax(0,10rem)_minmax(0,1fr)] gap-x-3 gap-y-1 font-mono">
                                            {#each Object.entries(s.attrs) as [key, value] (key)}
                                                <dt class="truncate text-fg-muted">{key}</dt>
                                                <dd class="break-all">{JSON.stringify(value)}</dd>
                                            {/each}
                                        </dl>
                                    {/if}
                                    {#each logsOf(s) as l (l.id)}
                                        <p class="font-mono">
                                            <span class={levelClass[l.level] ?? 'text-fg'}>{l.level}</span>
                                            {l.body}
                                        </p>
                                    {:else}
                                        <p class="text-fg-subtle">No logs inside this span.</p>
                                    {/each}
                                </div>
                            {/if}
                        </li>
                    {:else}
                        <li class="px-4 py-6 text-center text-fg-muted">No spans yet.</li>
                    {/each}
                </ul>
            </section>

            <section class="panel min-w-0" aria-labelledby="logs-heading">
                <div class="flex items-baseline justify-between gap-2 border-b border-line px-4 py-3">
                    <h3 id="logs-heading" class="panel-title">Logs</h3>
                    <span class="text-xs text-fg-subtle">newest first</span>
                </div>
                <ul class="scroll-thin max-h-[28rem] overflow-y-auto">
                    {#each logs as l (l.id)}
                        <li class="grid grid-cols-[5.5rem_3rem_minmax(0,1fr)] items-baseline gap-3 border-b border-line px-4 py-1.5 last:border-b-0">
                            <span class="font-mono text-xs text-fg-subtle tabular-nums">
                                {formatEventTime(l.logged_at).slice(0, 8)}
                            </span>
                            <span class={['font-mono text-xs', levelClass[l.level] ?? 'text-fg']}>{l.level}</span>
                            <span class="font-mono text-xs break-words">{l.body}</span>
                        </li>
                    {:else}
                        <li class="px-4 py-6 text-center text-fg-muted">No logs yet.</li>
                    {/each}
                </ul>
            </section>
        </div>
    {:else}
        <p class="text-fg-muted">Loading telemetry…</p>
    {/if}
</div>
