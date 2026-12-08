<script lang="ts">
    import RefreshCwIcon from '@lucide/svelte/icons/refresh-cw';
    import { Button } from '@ui-sdk/svelte/button';
    import { Meter, MeterIndicator, MeterLabel, MeterTrack, MeterValue } from '@ui-sdk/svelte/meter';
    import { toast } from '@ui-sdk/svelte/toast';
    import CopyButton from '@/components/CopyButton.svelte';
    import Tip from '@/components/Tip.svelte';
    import { requestDeviceInfo } from '@/lib/api';
    import { formatBytes, formatRelativeTime } from '@/lib/format';

    interface Props {
        deviceId: number;
        deviceName: string;
        info: Record<string, unknown>;
        updatedAt: string | null;
        online: boolean;
    }

    let { deviceId, deviceName, info, updatedAt, online }: Props = $props();

    let refreshing = $state(false);
    let refreshedFrom: string | null = null;
    let refreshTimer: ReturnType<typeof setTimeout> | undefined;

    // Any newer report ends the wait, including the device's regular sample.
    $effect(() => {
        if (refreshing && updatedAt !== refreshedFrom) {
            refreshing = false;
            clearTimeout(refreshTimer);
        }
    });

    $effect(() => () => clearTimeout(refreshTimer));

    async function refresh() {
        refreshing = true;
        refreshedFrom = updatedAt;
        try {
            await requestDeviceInfo(deviceId);
        } catch (err) {
            refreshing = false;
            toast.error('Could not refresh', {
                description: err instanceof Error ? err.message : 'The server did not accept the request.',
            });
            return;
        }
        refreshTimer = setTimeout(() => {
            if (!refreshing) {
                return;
            }
            refreshing = false;
            toast.info(`${deviceName} did not answer`, {
                description: 'Its firmware may predate on-demand refresh. Flash the current SDK to enable it.',
            });
        }, 6000);
    }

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
    <div class="flex items-center justify-between gap-3 border-b border-line py-3 ps-4 pe-2">
        <h2 id="device-info-heading" class="panel-title">Device info</h2>
        <div class="flex items-center gap-1">
            {#if updatedAt}
                <span class="font-mono text-xs text-fg-subtle" title={new Date(updatedAt).toLocaleString()}>
                    {online ? 'updated' : 'last report'} {formatRelativeTime(updatedAt)}
                </span>
            {/if}
            <Tip label={online ? 'Ask the device for fresh info' : 'The device is offline'}>
                {#snippet trigger(props)}
                    <Button
                        {...props}
                        data-variant="ghost"
                        data-size="sm"
                        aria-label="Refresh device info"
                        class="-my-1.5"
                        aria-busy={refreshing}
                        disabled={!online || refreshing}
                        focusableWhenDisabled
                        onclick={() => void refresh()}
                    >
                        <RefreshCwIcon aria-hidden="true" class={refreshing ? 'animate-spin' : ''} />
                    </Button>
                {/snippet}
            </Tip>
        </div>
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
