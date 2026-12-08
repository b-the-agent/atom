<script lang="ts">
    import { Meter, MeterIndicator, MeterLabel, MeterTrack, MeterValue } from '@ui-sdk/svelte/meter';
    import CopyButton from '@/components/CopyButton.svelte';
    import { formatBytes, formatRelativeTime } from '@/lib/format';

    interface Props {
        info: Record<string, unknown>;
        updatedAt: string | null;
        online: boolean;
    }

    let { info, updatedAt, online }: Props = $props();

    type Row = { label: string; value: string; mono?: boolean; copy?: boolean };

    const num = (key: string) => (typeof info[key] === 'number' ? (info[key] as number) : undefined);
    const str = (key: string) => (typeof info[key] === 'string' && info[key] !== '' ? (info[key] as string) : undefined);

    function uptime(seconds: number): string {
        const d = Math.floor(seconds / 86400);
        const h = Math.floor((seconds % 86400) / 3600);
        const m = Math.floor((seconds % 3600) / 60);
        if (d > 0) {
            return `${d}d ${h}h`;
        }
        if (h > 0) {
            return `${h}h ${m}m`;
        }
        return m > 0 ? `${m}m` : `${Math.floor(seconds)}s`;
    }

    function signal(dbm: number): string {
        const quality = dbm >= -55 ? 'excellent' : dbm >= -67 ? 'good' : dbm >= -75 ? 'fair' : 'weak';
        return `${dbm} dBm, ${quality}`;
    }

    function sentence(raw: string): string {
        const words = raw.replaceAll('_', ' ');
        return words.charAt(0).toUpperCase() + words.slice(1);
    }

    function compact(rows: (Row | false | '' | 0 | undefined)[]): Row[] {
        return rows.filter((row): row is Row => !!row);
    }

    const heapFree = $derived(num('heap_free'));
    const heapTotal = $derived(num('heap_total'));
    const heapUsed = $derived(heapFree !== undefined && heapTotal ? heapTotal - heapFree : undefined);
    const hasInfo = $derived(Object.keys(info).length > 0);

    const health = $derived(
        compact([
            heapFree !== undefined && heapUsed === undefined && { label: 'Free memory', value: formatBytes(heapFree) },
            num('heap_min') !== undefined && { label: 'Lowest free', value: formatBytes(num('heap_min')!) },
            num('rssi') !== undefined && { label: 'Wi-Fi signal', value: signal(num('rssi')!) },
            num('uptime_s') !== undefined && { label: 'Uptime', value: uptime(num('uptime_s')!) },
            num('loop_max_ms') !== undefined && { label: 'Slowest loop', value: `${num('loop_max_ms')} ms` },
            str('reset_reason') && { label: 'Last reset', value: sentence(str('reset_reason')!) },
        ]),
    );

    const hardware = $derived(
        compact([
            str('chip') && {
                label: 'Chip',
                value: [
                    num('chip_revision') !== undefined ? `${str('chip')} rev ${num('chip_revision')}` : str('chip'),
                    num('cores') && `${num('cores')} ${num('cores') === 1 ? 'core' : 'cores'}`,
                    num('cpu_mhz') && `${num('cpu_mhz')} MHz`,
                ]
                    .filter(Boolean)
                    .join(' · '),
            },
            num('flash_bytes') !== undefined && { label: 'Flash', value: formatBytes(num('flash_bytes')!) },
            str('sdk') && { label: 'SDK', value: str('sdk')!, mono: true },
            str('ssid') && { label: 'Network', value: str('ssid')! },
            str('ip') && { label: 'IP address', value: str('ip')!, mono: true, copy: true },
            str('mac') && { label: 'MAC address', value: str('mac')!, mono: true, copy: true },
        ]),
    );
</script>

{#snippet rows(list: Row[])}
    <dl class="grid grid-cols-[6.5rem_minmax(0,1fr)] items-center gap-y-2 px-4 py-3">
        {#each list as row (row.label)}
            <dt class="text-fg-muted">{row.label}</dt>
            <dd class="flex min-w-0 items-center gap-1">
                <span class={['truncate', row.mono && 'font-mono text-xs']} title={row.value}>{row.value}</span>
                {#if row.copy}
                    <CopyButton text={row.value} label={`Copy ${row.label}`} />
                {/if}
            </dd>
        {/each}
    </dl>
{/snippet}

<section aria-labelledby="device-info-heading" class="panel">
    <div class="flex items-baseline justify-between gap-3 border-b border-line px-4 py-3">
        <h2 id="device-info-heading" class="panel-title">Device info</h2>
        {#if updatedAt}
            <span class="font-mono text-xs text-fg-subtle" title={new Date(updatedAt).toLocaleString()}>
                {online ? 'updated' : 'last report'} {formatRelativeTime(updatedAt)}
            </span>
        {/if}
    </div>

    {#if !hasInfo}
        <p class="px-4 py-5 text-fg-muted">
            Nothing reported yet. Memory, signal and chip details appear once the device connects with the Atom
            firmware SDK.
        </p>
    {:else}
        {#if heapUsed !== undefined && heapTotal}
            <Meter
                value={heapUsed}
                max={heapTotal}
                format={() => `${formatBytes(heapUsed)} of ${formatBytes(heapTotal)}`}
                class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-2 px-4 pt-3"
            >
                <MeterLabel class="text-fg-muted">Memory used</MeterLabel>
                <MeterValue class="text-xs tabular-nums" />
                <MeterTrack class="w-full">
                    <MeterIndicator />
                </MeterTrack>
            </Meter>
        {/if}
        {#if health.length > 0}
            {@render rows(health)}
        {/if}
        {#if hardware.length > 0}
            <div class="border-t border-line">
                {@render rows(hardware)}
            </div>
        {/if}
    {/if}
</section>
