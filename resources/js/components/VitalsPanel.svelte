<script lang="ts">
    import RefreshCwIcon from '@lucide/svelte/icons/refresh-cw';
    import { Button } from '@ui-sdk/svelte/button';
    import Sparkline from '@/components/Sparkline.svelte';
    import { formatBytes, formatDuration, formatRelativeTime } from '@/lib/format';
    import type { DeviceVital } from '@/types/deviceos';

    interface Props {
        /** Newest first, as the API returns them. */
        vitals: DeviceVital[];
        loading: boolean;
        refreshing: boolean;
        online: boolean;
        onRefresh: () => void;
    }

    let { vitals, loading, refreshing, online, onRefresh }: Props = $props();

    type Metric = { label: string; value: string; detail?: string };

    const latest = $derived(vitals[0] ?? null);

    const metrics = $derived.by((): Metric[] => {
        if (!latest) {
            return [];
        }
        const device = latest.payload.device ?? {};
        const cloudService = latest.payload.service?.cloud;
        const out: Metric[] = [];

        const uptime = device.system?.uptime;
        out.push({
            label: 'Uptime',
            value: uptime === undefined ? '—' : formatDuration(uptime),
            detail: cloudService?.uptime !== undefined ? `Connected ${formatDuration(cloudService.uptime)}` : undefined,
        });

        const memory = device.system?.memory;
        if (memory?.used !== undefined) {
            const percent = memory.total ? Math.round((memory.used / memory.total) * 100) : null;
            out.push({
                label: 'Memory used',
                value: formatBytes(memory.used),
                detail: memory.total ? `of ${formatBytes(memory.total)} · ${percent}%` : undefined,
            });
        } else {
            out.push({ label: 'Memory used', value: '—' });
        }

        const signal = device.network?.signal;
        if (signal?.strength !== undefined) {
            out.push({
                label: 'Signal',
                value: `${Math.round(signal.strength)}%`,
                detail: [signal.rssi !== undefined ? `${signal.rssi} dBm` : '', signal.at ?? ''].filter(Boolean).join(' · '),
            });
        } else if (signal?.rssi !== undefined) {
            out.push({ label: 'Signal', value: `${signal.rssi} dBm`, detail: signal.at });
        } else {
            out.push({ label: 'Signal', value: '—' });
        }

        const roundTrip = device.cloud?.coap?.round_trip;
        out.push({ label: 'Round trip', value: roundTrip === undefined ? '—' : `${roundTrip} ms` });

        const network = device.network?.connection;
        out.push({
            label: 'Network disconnects',
            value: String(network?.disconnects ?? '—'),
            detail: network?.attempts !== undefined ? `${network.attempts} connect attempts` : undefined,
        });

        const cloud = device.cloud?.connection;
        out.push({
            label: 'Cloud disconnects',
            value: String(cloud?.disconnects ?? '—'),
            detail: cloud?.attempts !== undefined ? `${cloud.attempts} connect attempts` : undefined,
        });

        const publishes = device.cloud?.publishes;
        out.push({
            label: 'Publishes',
            value: String(publishes?.sent ?? cloudService?.publish?.sent ?? '—'),
            detail: publishes?.rate_limited ? `${publishes.rate_limited} rate limited` : undefined,
        });

        const battery = device.power?.battery;
        if (battery?.charge !== undefined) {
            out.push({
                label: 'Battery',
                value: `${Math.round(battery.charge)}%`,
                detail: [battery.state, device.power?.source].filter(Boolean).join(' · ').replaceAll('_', ' '),
            });
        }

        return out;
    });

    const chronological = $derived([...vitals].reverse());

    const memorySeries = $derived(
        chronological.map((v) => v.payload.device?.system?.memory?.used).filter((n): n is number => typeof n === 'number'),
    );

    const signalUsesStrength = $derived(
        chronological.some((v) => typeof v.payload.device?.network?.signal?.strength === 'number'),
    );

    const signalSeries = $derived(
        chronological
            .map((v) =>
                signalUsesStrength ? v.payload.device?.network?.signal?.strength : v.payload.device?.network?.signal?.rssi,
            )
            .filter((n): n is number => typeof n === 'number'),
    );

    function range(values: number[], format: (n: number) => string): string {
        if (values.length === 0) {
            return '';
        }
        const [low, high] = [Math.min(...values), Math.max(...values)];
        return low === high ? format(low) : `${format(low)} – ${format(high)}`;
    }

    const signalFormat = $derived((n: number) => (signalUsesStrength ? `${Math.round(n)}%` : `${n} dBm`));
</script>

<section aria-labelledby="vitals-heading" class="panel mb-6">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line px-4 py-2">
        <h2 id="vitals-heading" class="panel-title">Vitals</h2>
        {#if latest}
            <span class="text-xs text-fg-subtle" title={new Date(latest.created_at).toLocaleString()}>
                Reported {formatRelativeTime(latest.created_at)}
                · {vitals.length} {vitals.length === 1 ? 'snapshot' : 'snapshots'} stored
            </span>
        {/if}
        <Button
            data-size="sm"
            class="ms-auto"
            onclick={onRefresh}
            disabled={!online || refreshing}
            focusableWhenDisabled
            title={online ? 'Ask the device for fresh vitals' : 'The device is offline'}
        >
            <RefreshCwIcon aria-hidden="true" class={refreshing ? 'animate-spin' : ''} />
            {refreshing ? 'Waiting…' : 'Refresh'}
        </Button>
    </div>

    {#if loading && !latest}
        <p class="px-4 py-6 text-fg-muted">Loading vitals…</p>
    {:else if !latest}
        <div class="px-4 py-6">
            <p class="text-fg">No vitals yet</p>
            <p class="mt-1 max-w-xl text-fg-muted">
                Devices send a diagnostics snapshot when they connect and on their publish period. Use Refresh to ask
                an online device for one now.
            </p>
        </div>
    {:else}
        <div class="grid gap-x-8 gap-y-5 p-4 lg:grid-cols-[minmax(0,1fr)_minmax(14rem,18rem)]">
            <dl class="grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-4">
                {#each metrics as metric (metric.label)}
                    <div class="min-w-0">
                        <dt class="truncate text-xs text-fg-muted">{metric.label}</dt>
                        <dd class="mt-0.5 truncate font-mono text-base text-fg tabular-nums">{metric.value}</dd>
                        {#if metric.detail}
                            <dd class="truncate text-xs text-fg-subtle">{metric.detail}</dd>
                        {/if}
                    </div>
                {/each}
            </dl>

            <div class="grid content-start gap-4 sm:grid-cols-2 lg:grid-cols-1">
                <figure class="min-w-0">
                    <figcaption class="flex items-baseline justify-between gap-2 text-xs">
                        <span class="text-fg-muted">Memory used</span>
                        <span class="truncate font-mono text-fg-subtle">{range(memorySeries, formatBytes)}</span>
                    </figcaption>
                    {#if memorySeries.length === 0}
                        <p class="mt-1 text-xs text-fg-subtle">Not reported</p>
                    {:else if memorySeries.length > 1}
                        <Sparkline values={memorySeries} label="Memory used over the stored snapshots" class="mt-1" />
                    {:else}
                        <p class="mt-1 text-xs text-fg-subtle">Needs two snapshots</p>
                    {/if}
                </figure>
                <figure class="min-w-0">
                    <figcaption class="flex items-baseline justify-between gap-2 text-xs">
                        <span class="text-fg-muted">{signalUsesStrength ? 'Signal strength' : 'RSSI'}</span>
                        <span class="truncate font-mono text-fg-subtle">{range(signalSeries, signalFormat)}</span>
                    </figcaption>
                    {#if signalSeries.length === 0}
                        <p class="mt-1 text-xs text-fg-subtle">Not reported</p>
                    {:else if signalSeries.length > 1}
                        <Sparkline values={signalSeries} label="Signal over the stored snapshots" class="mt-1" />
                    {:else}
                        <p class="mt-1 text-xs text-fg-subtle">Needs two snapshots</p>
                    {/if}
                </figure>
            </div>
        </div>
    {/if}
</section>
