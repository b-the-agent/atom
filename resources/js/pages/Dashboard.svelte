<script lang="ts">
    import { Link, router } from '@inertiajs/svelte';
    import EventFirehose from '@/components/EventFirehose.svelte';
    import RegisterDeviceModal from '@/components/RegisterDeviceModal.svelte';
    import StatusBadge from '@/components/StatusBadge.svelte';
    import { formatRelativeTime } from '@/lib/format';
    import { TelemetrySocket } from '@/lib/ws';
    import type {
        ConnectionState,
        DashboardProps,
        Device,
        DeviceEvent,
        PresenceFrame,
    } from '@/types/deviceos';

    let {
        devices = [],
        recentEvents = [],
        stats,
        apiToken,
        fleets = [],
    }: DashboardProps = $props();

    let liveDevices = $state<Device[]>([]);
    let liveEvents = $state<DeviceEvent[]>([]);
    let liveEventDelta = $state(0);
    let connectionState = $state<ConnectionState>('disconnected');
    let selectedFleet = $state('');
    let searchQuery = $state('');
    let onlineOnly = $state(false);
    let prefixFilter = $state('');
    let firehosePaused = $state(false);
    let registerOpen = $state(false);
    let socket: TelemetrySocket | null = null;

    $effect(() => {
        liveDevices = devices.map((d) => ({ ...d }));
    });

    $effect(() => {
        liveEvents = recentEvents.slice(0, 200);
        liveEventDelta = 0;
    });

    $effect(() => {
        const token = apiToken;
        if (!token) {
            connectionState = 'disconnected';
            return;
        }

        const ws = new TelemetrySocket({
            token,
            prefix: prefixFilter,
            fleet: selectedFleet,
            onStateChange: (state) => {
                connectionState = state;
            },
            onPresence: (frame: PresenceFrame) => {
                liveDevices = liveDevices.map((d) =>
                    d.id === frame.device_id || d.uid === frame.uid
                        ? {
                              ...d,
                              online: frame.online,
                              last_seen_at: new Date().toISOString(),
                          }
                        : d,
                );
            },
            onEvent: (event: DeviceEvent) => {
                liveEventDelta += 1;
                if (firehosePaused) {
                    return;
                }
                if (selectedFleet && event.fleet && event.fleet !== selectedFleet) {
                    return;
                }
                prependEvent(event);
            },
        });

        socket = ws;
        ws.connect();

        return () => {
            ws.close();
            if (socket === ws) {
                socket = null;
            }
        };
    });

    $effect(() => {
        socket?.updateSubscription(prefixFilter, selectedFleet);
    });

    function prependEvent(event: DeviceEvent) {
        if (liveEvents.some((e) => e.id === event.id && e.published_at === event.published_at)) {
            return;
        }
        liveEvents = [event, ...liveEvents].slice(0, 200);
    }

    const availableFleets = $derived.by(() => {
        const set = new Set<string>(fleets);
        for (const d of liveDevices) {
            if (d.fleet) {
                set.add(d.fleet);
            }
        }
        return Array.from(set).sort((a, b) => a.localeCompare(b));
    });

    const filteredDevices = $derived.by(() => {
        const q = searchQuery.trim().toLowerCase();
        return liveDevices.filter((d) => {
            if (selectedFleet && d.fleet !== selectedFleet) {
                return false;
            }
            if (onlineOnly && !d.online) {
                return false;
            }
            if (!q) {
                return true;
            }
            return (
                d.name.toLowerCase().includes(q) ||
                d.uid.toLowerCase().includes(q) ||
                d.fleet.toLowerCase().includes(q) ||
                d.platform.toLowerCase().includes(q) ||
                d.firmware_version.toLowerCase().includes(q)
            );
        });
    });

    const totalDevicesCount = $derived(Math.max(liveDevices.length, stats?.total_devices ?? 0));
    const onlineDevicesCount = $derived(liveDevices.filter((d) => d.online).length);
    const activeFleetsCount = $derived(Math.max(availableFleets.length, stats?.fleets_count ?? 0));
    const totalEventsCount = $derived((stats?.total_events ?? liveEvents.length) + liveEventDelta);
    const onlinePercent = $derived(
        totalDevicesCount > 0 ? Math.round((onlineDevicesCount / totalDevicesCount) * 100) : 0,
    );

    function handleDeviceCreated(device: Device) {
        if (!liveDevices.some((d) => d.id === device.id)) {
            liveDevices = [device, ...liveDevices];
        }
        router.reload({ only: ['devices', 'stats', 'fleets'] });
    }
</script>

<svelte:head>
    <title>DIY DeviceOS — Fleet Control Plane</title>
</svelte:head>

<div class="min-h-screen bg-zinc-950 text-zinc-100">
    <header class="sticky top-0 z-30 border-b border-zinc-800/90 bg-zinc-950/90 backdrop-blur-md">
        <div class="mx-auto flex max-w-[1440px] flex-wrap items-center justify-between gap-3 px-4 py-3.5 sm:px-6">
            <div class="flex items-center gap-3">
                <div class="flex h-9 w-9 items-center justify-center rounded-lg border border-cyan-500/30 bg-cyan-500/10 font-mono text-sm font-bold text-cyan-300">
                    OS
                </div>
                <div>
                    <div class="flex items-center gap-2.5">
                        <h1 class="text-base font-semibold tracking-tight text-zinc-100">DIY DeviceOS</h1>
                        <span class="hidden sm:inline-block rounded border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-zinc-400">
                            Control Plane
                        </span>
                    </div>
                    <p class="font-mono text-[11px] text-zinc-500">
                        Telemetry &amp; Fleet Orchestration
                    </p>
                </div>
            </div>

            <div class="flex flex-wrap items-center gap-2.5">
                <StatusBadge kind="connection" state={connectionState} />

                <select
                    bind:value={selectedFleet}
                    aria-label="Filter by fleet"
                    class="rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-1.5 font-mono text-xs text-zinc-200 focus:border-cyan-500/60 focus:outline-none"
                >
                    <option value="">All Fleets ({availableFleets.length})</option>
                    {#each availableFleets as f (f)}
                        <option value={f}>fleet:{f}</option>
                    {/each}
                </select>

                <button
                    type="button"
                    onclick={() => (registerOpen = true)}
                    class="inline-flex items-center gap-1.5 rounded-lg bg-cyan-400 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 transition hover:bg-cyan-300 cursor-pointer"
                >
                    <span>+ Register Device</span>
                </button>
            </div>
        </div>
    </header>

    <main class="mx-auto max-w-[1440px] px-4 py-6 sm:px-6 space-y-6">
        <section class="grid grid-cols-2 gap-3 lg:grid-cols-4 sm:gap-4" aria-label="Fleet metrics">
            <div class="rounded-xl border border-zinc-800 bg-zinc-900/70 p-4">
                <p class="font-mono text-[11px] uppercase tracking-wider text-zinc-500">Total Devices</p>
                <div class="mt-2 flex items-baseline justify-between">
                    <p class="font-mono text-2xl font-semibold text-zinc-100">{totalDevicesCount}</p>
                    <span class="font-mono text-[11px] text-zinc-500">provisioned</span>
                </div>
            </div>

            <div class="rounded-xl border border-zinc-800 bg-zinc-900/70 p-4">
                <p class="font-mono text-[11px] uppercase tracking-wider text-zinc-500">Online Now</p>
                <div class="mt-2 flex items-baseline justify-between">
                    <p class="font-mono text-2xl font-semibold text-emerald-400">{onlineDevicesCount}</p>
                    <span class="font-mono text-[11px] text-emerald-400/80">{onlinePercent}% active</span>
                </div>
            </div>

            <div class="rounded-xl border border-zinc-800 bg-zinc-900/70 p-4">
                <p class="font-mono text-[11px] uppercase tracking-wider text-zinc-500">Active Fleets</p>
                <div class="mt-2 flex items-baseline justify-between">
                    <p class="font-mono text-2xl font-semibold text-cyan-300">{activeFleetsCount}</p>
                    <span class="font-mono text-[11px] text-zinc-500">
                        {selectedFleet ? `filtered: ${selectedFleet}` : 'all fleets'}
                    </span>
                </div>
            </div>

            <div class="rounded-xl border border-zinc-800 bg-zinc-900/70 p-4">
                <p class="font-mono text-[11px] uppercase tracking-wider text-zinc-500">Events Captured</p>
                <div class="mt-2 flex items-baseline justify-between">
                    <p class="font-mono text-2xl font-semibold text-zinc-100">{totalEventsCount}</p>
                    <span class="font-mono text-[11px] text-cyan-400/80">
                        {liveEventDelta > 0 ? `+${liveEventDelta} live` : 'bus ready'}
                    </span>
                </div>
            </div>
        </section>

        <section class="grid grid-cols-1 gap-6 xl:grid-cols-12 items-start">
            <div class="xl:col-span-7 rounded-xl border border-zinc-800 bg-zinc-900/70 overflow-hidden">
                <div class="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800 bg-zinc-900/90 px-4 py-3">
                    <div>
                        <div class="flex items-center gap-2">
                            <h2 class="text-sm font-semibold tracking-tight text-zinc-100">Fleet Devices</h2>
                            <span class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                                {filteredDevices.length}
                            </span>
                        </div>
                        <p class="mt-0.5 text-xs text-zinc-500">
                            Live presence synced via WebSocket
                        </p>
                    </div>

                    <div class="flex flex-wrap items-center gap-2">
                        <input
                            type="search"
                            bind:value={searchQuery}
                            placeholder="Search name, UID, platform…"
                            aria-label="Search devices"
                            class="w-48 sm:w-56 rounded-md border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                        />
                        <button
                            type="button"
                            onclick={() => (onlineOnly = !onlineOnly)}
                            class={`rounded-md border px-2.5 py-1.5 font-mono text-xs transition cursor-pointer ${
                                onlineOnly
                                    ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                                    : 'border-zinc-800 bg-zinc-950 text-zinc-400 hover:text-zinc-200'
                            }`}
                        >
                            Online only
                        </button>
                    </div>
                </div>

                {#if filteredDevices.length === 0}
                    <div class="flex flex-col items-center justify-center px-6 py-16 text-center">
                        <p class="font-mono text-xs uppercase tracking-widest text-zinc-500">
                            No devices found
                        </p>
                        <p class="mt-2 max-w-sm text-xs text-zinc-500">
                            {#if liveDevices.length === 0}
                                Register your first hardware node or virtual SDK device to start streaming telemetry.
                            {:else}
                                No devices match the active fleet or search filters.
                            {/if}
                        </p>
                        {#if liveDevices.length === 0}
                            <button
                                type="button"
                                onclick={() => (registerOpen = true)}
                                class="mt-4 rounded-lg bg-cyan-400 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-cyan-300 cursor-pointer"
                            >
                                + Register Device
                            </button>
                        {/if}
                    </div>
                {:else}
                    <div class="overflow-x-auto">
                        <table class="w-full text-left border-collapse">
                            <thead>
                                <tr class="border-b border-zinc-800/80 bg-zinc-950/50 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                                    <th class="px-4 py-2.5 font-medium">Status</th>
                                    <th class="px-4 py-2.5 font-medium">Device</th>
                                    <th class="px-4 py-2.5 font-medium">Fleet</th>
                                    <th class="px-4 py-2.5 font-medium">Platform / FW</th>
                                    <th class="px-4 py-2.5 font-medium text-right">Vars / Fns</th>
                                    <th class="px-4 py-2.5 font-medium text-right">Last Seen</th>
                                </tr>
                            </thead>
                            <tbody class="divide-y divide-zinc-800/70">
                                {#each filteredDevices as device (device.id)}
                                    {@const varCount = Object.keys(device.variables ?? {}).length}
                                    {@const fnCount = (device.functions ?? []).length}
                                    <tr class="group hover:bg-zinc-800/35 transition-colors">
                                        <td class="px-4 py-3 whitespace-nowrap">
                                            <StatusBadge kind="device" online={device.online} compact />
                                        </td>
                                        <td class="px-4 py-3">
                                            <Link
                                                href={`/devices/${device.id}`}
                                                class="block font-medium text-sm text-zinc-100 group-hover:text-cyan-300 transition-colors"
                                            >
                                                {device.name}
                                            </Link>
                                            <span class="font-mono text-[11px] text-zinc-500">
                                                {device.uid}
                                            </span>
                                        </td>
                                        <td class="px-4 py-3 whitespace-nowrap">
                                            <span class="inline-flex rounded border border-zinc-700/80 bg-zinc-950 px-2 py-0.5 font-mono text-[11px] text-zinc-300">
                                                {device.fleet || 'default'}
                                            </span>
                                        </td>
                                        <td class="px-4 py-3 whitespace-nowrap font-mono text-xs">
                                            <div class="text-zinc-200">{device.platform || 'unknown'}</div>
                                            <div class="text-[11px] text-zinc-500">
                                                v{device.firmware_version || '0.0.0'}
                                            </div>
                                        </td>
                                        <td class="px-4 py-3 whitespace-nowrap text-right font-mono text-xs">
                                            <span class="inline-flex items-center gap-1 rounded bg-zinc-800/80 px-1.5 py-0.5 text-[11px] text-zinc-300" title="Variables">
                                                <span class="text-zinc-500">V</span>{varCount}
                                            </span>
                                            <span class="ml-1 inline-flex items-center gap-1 rounded bg-zinc-800/80 px-1.5 py-0.5 text-[11px] text-cyan-300" title="Functions">
                                                <span class="text-zinc-500">F</span>{fnCount}
                                            </span>
                                        </td>
                                        <td class="px-4 py-3 whitespace-nowrap text-right font-mono text-xs text-zinc-400">
                                            <Link
                                                href={`/devices/${device.id}`}
                                                class="hover:text-cyan-300 transition-colors"
                                            >
                                                {formatRelativeTime(device.last_seen_at)}
                                            </Link>
                                        </td>
                                    </tr>
                                {/each}
                            </tbody>
                        </table>
                    </div>
                {/if}
            </div>

            <div class="xl:col-span-5">
                <EventFirehose
                    events={liveEvents}
                    {apiToken}
                    {connectionState}
                    prefix={prefixFilter}
                    paused={firehosePaused}
                    defaultFleet={selectedFleet || 'default'}
                    maxHeightClass="h-[520px]"
                    onPrefixChange={(val) => (prefixFilter = val)}
                    onTogglePause={() => (firehosePaused = !firehosePaused)}
                    onClear={() => (liveEvents = [])}
                    onPublished={(ev) => prependEvent(ev)}
                />
            </div>
        </section>
    </main>
</div>

<RegisterDeviceModal
    open={registerOpen}
    {apiToken}
    fleets={availableFleets}
    onClose={() => (registerOpen = false)}
    onCreated={handleDeviceCreated}
/>
