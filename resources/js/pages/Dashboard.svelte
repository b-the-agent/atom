<script lang="ts">
    import { Link, page, router } from '@inertiajs/svelte';
    import AccountMenu from '@/components/AccountMenu.svelte';
    import EventFirehose from '@/components/EventFirehose.svelte';
    import RegisterDeviceModal from '@/components/RegisterDeviceModal.svelte';
    import StatusBadge from '@/components/StatusBadge.svelte';
    import UploadReleaseModal from '@/components/UploadReleaseModal.svelte';
    import { deleteFirmwareRelease, rolloutFleetOta } from '@/lib/api';
    import { formatBytes, formatRelativeTime, shortSha } from '@/lib/format';
    import { TelemetrySocket } from '@/lib/ws';
    import type {
        ConnectionState,
        DashboardProps,
        Device,
        DeviceEvent,
        FirmwareRelease,
        OtaDeployment,
        OtaStatusFrame,
        PresenceFrame,
    } from '@/types/deviceos';

    let {
        devices = [],
        recentEvents = [],
        stats,
        fleets = [],
        releases = [],
        deployments = [],
    }: DashboardProps = $props();

    const status = $derived.by(() => {
        const flashed = (page.flash as Record<string, unknown>).status;
        return typeof flashed === 'string' ? flashed : null;
    });

    let liveDevices = $state<Device[]>([]);
    let liveEvents = $state<DeviceEvent[]>([]);
    let liveReleases = $state<FirmwareRelease[]>([]);
    let liveDeployments = $state<OtaDeployment[]>([]);
    let liveEventDelta = $state(0);
    let connectionState = $state<ConnectionState>('disconnected');
    let selectedFleet = $state('');
    let searchQuery = $state('');
    let onlineOnly = $state(false);
    let prefixFilter = $state('');
    let firehosePaused = $state(false);
    let registerOpen = $state(false);
    let uploadReleaseOpen = $state(false);
    let rolloutOnlineOnly = $state(true);
    let rollingOutReleaseId = $state<number | null>(null);
    let confirmDeleteReleaseId = $state<number | null>(null);
    let deletingReleaseId = $state<number | null>(null);
    let otaNotice = $state<string | null>(null);
    let otaError = $state<string | null>(null);
    let socket: TelemetrySocket | null = null;

    $effect(() => {
        liveDevices = devices.map((d) => ({ ...d }));
    });

    $effect(() => {
        liveEvents = recentEvents.slice(0, 200);
        liveEventDelta = 0;
    });

    $effect(() => {
        liveReleases = releases.map((r) => ({ ...r }));
    });

    $effect(() => {
        liveDeployments = deployments.map((d) => ({ ...d }));
    });

    $effect(() => {

        const ws = new TelemetrySocket({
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
            onOtaStatus: (frame: OtaStatusFrame) => {
                applyOtaFrame(frame);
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

    function applyOtaFrame(frame: OtaStatusFrame) {
        const now = new Date().toISOString();
        const isTerminal = frame.status === 'succeeded' || frame.status === 'failed';
        const existingIndex = liveDeployments.findIndex((d) => d.id === frame.deployment_id);

        if (existingIndex >= 0) {
            const existing = liveDeployments[existingIndex];
            const updated: OtaDeployment = {
                ...existing,
                status: frame.status,
                progress: frame.progress,
                error_message: frame.error ?? (frame.status === 'failed' ? existing.error_message : ''),
                started_at: existing.started_at ?? now,
                completed_at: isTerminal ? now : existing.completed_at,
                updated_at: now,
            };
            liveDeployments = [
                updated,
                ...liveDeployments.filter((d) => d.id !== frame.deployment_id),
            ].slice(0, 50);
        } else {
            const created: OtaDeployment = {
                id: frame.deployment_id,
                uid: `ota-${frame.deployment_id}`,
                release_id: frame.release_id,
                device_id: frame.device_id,
                status: frame.status,
                progress: frame.progress,
                error_message: frame.error ?? '',
                started_at: now,
                completed_at: isTerminal ? now : null,
                created_at: now,
                updated_at: now,
            };
            liveDeployments = [created, ...liveDeployments].slice(0, 50);
        }

        if (frame.status === 'succeeded') {
            const rel = liveReleases.find((r) => r.id === frame.release_id);
            if (rel) {
                liveDevices = liveDevices.map((d) =>
                    d.id === frame.device_id ? { ...d, firmware_version: rel.version } : d,
                );
            }
        }
    }

    const deviceById = $derived.by(() => {
        const map = new Map<number, Device>();
        for (const d of liveDevices) {
            map.set(d.id, d);
        }
        return map;
    });

    const releaseById = $derived.by(() => {
        const map = new Map<number, FirmwareRelease>();
        for (const r of liveReleases) {
            map.set(r.id, r);
        }
        return map;
    });

    const latestDeploymentByDevice = $derived.by(() => {
        const map = new Map<number, OtaDeployment>();
        for (const dep of liveDeployments) {
            if (!map.has(dep.device_id)) {
                map.set(dep.device_id, dep);
            }
        }
        return map;
    });

    const filteredReleases = $derived.by(() => {
        if (!selectedFleet) {
            return liveReleases;
        }
        return liveReleases.filter((r) => !r.fleet || r.fleet === selectedFleet);
    });

    const activeOtaCount = $derived(
        liveDeployments.filter(
            (d) =>
                d.status === 'pending' ||
                d.status === 'downloading' ||
                d.status === 'flashing' ||
                d.status === 'rebooting',
        ).length,
    );

    const recentDeployments = $derived(liveDeployments.slice(0, 12));

    function handleReleaseUploaded(release: FirmwareRelease) {
        if (!liveReleases.some((r) => r.id === release.id)) {
            liveReleases = [release, ...liveReleases];
        }
        otaError = null;
        otaNotice = `Uploaded firmware v${release.version} (${release.platform}) for fleet:${release.fleet || 'default'}.`;
        router.reload({ only: ['releases', 'fleets'] });
    }

    async function handleRolloutFleet(release: FirmwareRelease) {
        const targetFleet = release.fleet || selectedFleet || 'default';
        rollingOutReleaseId = release.id;
        otaError = null;
        otaNotice = null;
        try {
            const res = await rolloutFleetOta(targetFleet, {
                release_id: release.id,
                online_only: rolloutOnlineOnly,
            });
            if (res.deployments?.length) {
                const incomingIds = new Set(res.deployments.map((d) => d.id));
                liveDeployments = [
                    ...res.deployments,
                    ...liveDeployments.filter((d) => !incomingIds.has(d.id)),
                ].slice(0, 50);
            }
            const total = res.deployments?.length ?? 0;
            otaNotice =
                total > 0
                    ? `Rolled out v${release.version} to fleet:${targetFleet} — ${res.dispatched_count}/${total} dispatched.`
                    : `No matching devices in fleet:${targetFleet} for v${release.version}.`;
        } catch (err) {
            otaError = err instanceof Error ? err.message : 'Failed to start fleet OTA rollout';
        } finally {
            rollingOutReleaseId = null;
        }
    }

    async function handleDeleteRelease(releaseId: number) {
        deletingReleaseId = releaseId;
        otaError = null;
        try {
            await deleteFirmwareRelease(releaseId);
            liveReleases = liveReleases.filter((r) => r.id !== releaseId);
            confirmDeleteReleaseId = null;
        } catch (err) {
            otaError = err instanceof Error ? err.message : 'Failed to delete firmware release';
        } finally {
            deletingReleaseId = null;
        }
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
                    onclick={() => (uploadReleaseOpen = true)}
                    class="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-medium text-zinc-200 transition hover:border-cyan-500/50 hover:text-cyan-300 cursor-pointer"
                >
                    <span>+ Upload Firmware</span>
                </button>

                <button
                    type="button"
                    onclick={() => (registerOpen = true)}
                    class="inline-flex items-center gap-1.5 rounded-lg bg-cyan-400 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 transition hover:bg-cyan-300 cursor-pointer"
                >
                    <span>+ Register Device</span>
                </button>

                <AccountMenu />
            </div>
        </div>
    </header>

    <main class="mx-auto max-w-[1440px] px-4 py-6 sm:px-6 space-y-6">
        {#if status}
            <p role="status" class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-sm text-emerald-200">
                {status}
            </p>
        {/if}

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
                                Register your first device and flash it with the PlatformIO firmware SDK to start streaming telemetry.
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
                                    {@const deviceOta = latestDeploymentByDevice.get(device.id)}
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
                                            <div class="mt-0.5 flex items-center gap-1.5 text-[11px] text-zinc-500">
                                                <span>v{device.firmware_version || '0.0.0'}</span>
                                                {#if deviceOta && deviceOta.status !== 'succeeded'}
                                                    <StatusBadge
                                                        kind="ota"
                                                        status={deviceOta.status}
                                                        progress={deviceOta.progress}
                                                        compact
                                                    />
                                                {/if}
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

        <section class="rounded-xl border border-zinc-800 bg-zinc-900/70 overflow-hidden" aria-label="Firmware Releases and Fleet OTA">
            <div class="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-800 bg-zinc-900/90 px-4 py-3">
                <div>
                    <div class="flex flex-wrap items-center gap-2">
                        <h2 class="text-sm font-semibold tracking-tight text-zinc-100">
                            Firmware Releases &amp; Fleet OTA
                        </h2>
                        <span class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                            {filteredReleases.length}
                        </span>
                        {#if activeOtaCount > 0}
                            <span class="inline-flex items-center gap-1.5 rounded-full border border-cyan-500/30 bg-cyan-500/10 px-2 py-0.5 font-mono text-[10px] text-cyan-300">
                                <span class="h-1.5 w-1.5 rounded-full bg-cyan-400 animate-pulse"></span>
                                {activeOtaCount} active OTA
                            </span>
                        {/if}
                    </div>
                    <p class="mt-0.5 text-xs text-zinc-500">
                        Upload signed firmware images and trigger live fleet-wide rollouts
                    </p>
                </div>

                <div class="flex flex-wrap items-center gap-2">
                    <button
                        type="button"
                        onclick={() => (rolloutOnlineOnly = !rolloutOnlineOnly)}
                        class={`rounded-md border px-2.5 py-1.5 font-mono text-xs transition cursor-pointer ${
                            rolloutOnlineOnly
                                ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                                : 'border-zinc-800 bg-zinc-950 text-zinc-400 hover:text-zinc-200'
                        }`}
                        title="Only target online devices during fleet rollout"
                    >
                        Rollout: {rolloutOnlineOnly ? 'Online only' : 'All devices'}
                    </button>
                    <button
                        type="button"
                        onclick={() => (uploadReleaseOpen = true)}
                        class="inline-flex items-center gap-1.5 rounded-lg bg-cyan-400 px-3 py-1.5 text-xs font-semibold text-zinc-950 transition hover:bg-cyan-300 cursor-pointer"
                    >
                        <span>+ Upload Firmware</span>
                    </button>
                </div>
            </div>

            {#if otaNotice}
                <div class="flex items-center justify-between gap-2 border-b border-emerald-500/20 bg-emerald-500/10 px-4 py-2 text-xs text-emerald-300">
                    <span>{otaNotice}</span>
                    <button
                        type="button"
                        onclick={() => (otaNotice = null)}
                        class="font-mono text-[11px] text-emerald-200/80 hover:text-emerald-100 cursor-pointer"
                    >
                        dismiss
                    </button>
                </div>
            {/if}

            {#if otaError}
                <div class="flex items-center justify-between gap-2 border-b border-rose-500/20 bg-rose-500/10 px-4 py-2 text-xs text-rose-300">
                    <span>{otaError}</span>
                    <button
                        type="button"
                        onclick={() => (otaError = null)}
                        class="font-mono text-[11px] text-rose-200/80 hover:text-rose-100 cursor-pointer"
                    >
                        dismiss
                    </button>
                </div>
            {/if}

            {#if filteredReleases.length === 0}
                <div class="flex flex-col items-center justify-center px-6 py-12 text-center">
                    <p class="font-mono text-xs uppercase tracking-widest text-zinc-500">
                        No firmware releases uploaded
                    </p>
                    <p class="mt-2 max-w-md text-xs text-zinc-500">
                        Upload a <span class="font-mono text-zinc-300">.bin</span> firmware image to flash individual devices or roll out updates across a fleet.
                    </p>
                    <button
                        type="button"
                        onclick={() => (uploadReleaseOpen = true)}
                        class="mt-4 rounded-lg bg-cyan-400 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-cyan-300 cursor-pointer"
                    >
                        + Upload Firmware
                    </button>
                </div>
            {:else}
                <div class="overflow-x-auto">
                    <table class="w-full text-left border-collapse">
                        <thead>
                            <tr class="border-b border-zinc-800/80 bg-zinc-950/50 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                                <th class="px-4 py-2.5 font-medium">Version / Binary</th>
                                <th class="px-4 py-2.5 font-medium">Platform</th>
                                <th class="px-4 py-2.5 font-medium">Fleet</th>
                                <th class="px-4 py-2.5 font-medium">Size / SHA-256</th>
                                <th class="px-4 py-2.5 font-medium">Uploaded</th>
                                <th class="px-4 py-2.5 font-medium text-right">Actions</th>
                            </tr>
                        </thead>
                        <tbody class="divide-y divide-zinc-800/70">
                            {#each filteredReleases as release (release.id)}
                                <tr class="hover:bg-zinc-800/30 transition-colors">
                                    <td class="px-4 py-3">
                                        <div class="flex items-center gap-2">
                                            <span class="font-mono text-sm font-semibold text-cyan-300">
                                                v{release.version}
                                            </span>
                                            <span class="font-mono text-[11px] text-zinc-400">
                                                {release.filename}
                                            </span>
                                        </div>
                                        {#if release.notes}
                                            <p class="mt-0.5 max-w-md truncate text-xs text-zinc-500" title={release.notes}>
                                                {release.notes}
                                            </p>
                                        {/if}
                                    </td>
                                    <td class="px-4 py-3 whitespace-nowrap font-mono text-xs text-zinc-200">
                                        {release.platform}
                                    </td>
                                    <td class="px-4 py-3 whitespace-nowrap">
                                        <span class="inline-flex rounded border border-zinc-700/80 bg-zinc-950 px-2 py-0.5 font-mono text-[11px] text-zinc-300">
                                            {release.fleet || 'default'}
                                        </span>
                                    </td>
                                    <td class="px-4 py-3 whitespace-nowrap font-mono text-xs">
                                        <div class="text-zinc-200">{formatBytes(release.size_bytes)}</div>
                                        <div class="text-[11px] text-zinc-500" title={release.sha256}>
                                            sha256:{shortSha(release.sha256)}
                                        </div>
                                    </td>
                                    <td class="px-4 py-3 whitespace-nowrap font-mono text-xs text-zinc-400">
                                        {formatRelativeTime(release.created_at)}
                                    </td>
                                    <td class="px-4 py-3 whitespace-nowrap text-right">
                                        <div class="inline-flex items-center gap-2">
                                            <button
                                                type="button"
                                                disabled={rollingOutReleaseId === release.id}
                                                onclick={() => handleRolloutFleet(release)}
                                                class="rounded-md border border-cyan-500/40 bg-cyan-500/15 px-2.5 py-1 font-mono text-xs font-medium text-cyan-200 transition hover:bg-cyan-500/25 disabled:opacity-50 cursor-pointer"
                                            >
                                                {rollingOutReleaseId === release.id ? 'Rolling out…' : 'Rollout to Fleet'}
                                            </button>

                                            {#if confirmDeleteReleaseId === release.id}
                                                <div class="inline-flex items-center gap-1 rounded-md border border-rose-500/40 bg-rose-950/60 px-2 py-0.5">
                                                    <button
                                                        type="button"
                                                        disabled={deletingReleaseId === release.id}
                                                        onclick={() => handleDeleteRelease(release.id)}
                                                        class="rounded bg-rose-500 px-1.5 py-0.5 text-[11px] font-semibold text-white hover:bg-rose-400 disabled:opacity-50 cursor-pointer"
                                                    >
                                                        {deletingReleaseId === release.id ? '…' : 'Confirm'}
                                                    </button>
                                                    <button
                                                        type="button"
                                                        onclick={() => (confirmDeleteReleaseId = null)}
                                                        class="rounded bg-zinc-800 px-1.5 py-0.5 text-[11px] text-zinc-300 hover:bg-zinc-700 cursor-pointer"
                                                    >
                                                        Cancel
                                                    </button>
                                                </div>
                                            {:else}
                                                <button
                                                    type="button"
                                                    onclick={() => (confirmDeleteReleaseId = release.id)}
                                                    class="rounded-md border border-rose-500/30 bg-rose-500/10 px-2.5 py-1 text-xs text-rose-300 transition hover:bg-rose-500/20 cursor-pointer"
                                                >
                                                    Delete
                                                </button>
                                            {/if}
                                        </div>
                                    </td>
                                </tr>
                            {/each}
                        </tbody>
                    </table>
                </div>
            {/if}

            {#if recentDeployments.length > 0}
                <div class="border-t border-zinc-800 bg-zinc-950/50 px-4 py-3.5 space-y-2.5">
                    <div class="flex items-center justify-between">
                        <p class="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                            Live &amp; Recent OTA Deployments
                        </p>
                        <span class="font-mono text-[11px] text-zinc-500">
                            streaming via <span class="text-cyan-400">ota.status</span>
                        </span>
                    </div>

                    <div class="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3">
                        {#each recentDeployments as dep (dep.id)}
                            {@const dev = deviceById.get(dep.device_id)}
                            {@const rel = releaseById.get(dep.release_id)}
                            {@const inFlight =
                                dep.status === 'pending' ||
                                dep.status === 'downloading' ||
                                dep.status === 'flashing' ||
                                dep.status === 'rebooting'}
                            <div class="rounded-lg border border-zinc-800/90 bg-zinc-900/70 p-3 space-y-2">
                                <div class="flex items-center justify-between gap-2">
                                    <div class="min-w-0">
                                        <Link
                                            href={`/devices/${dep.device_id}`}
                                            class="block truncate text-xs font-medium text-zinc-100 hover:text-cyan-300 transition-colors"
                                        >
                                            {dev ? dev.name : `Device #${dep.device_id}`}
                                        </Link>
                                        <p class="font-mono text-[11px] text-zinc-500">
                                            {rel ? `v${rel.version} · ${rel.platform}` : `release #${dep.release_id}`}
                                        </p>
                                    </div>
                                    <StatusBadge
                                        kind="ota"
                                        status={dep.status}
                                        progress={dep.progress}
                                        compact
                                    />
                                </div>

                                {#if inFlight}
                                    <div class="space-y-1">
                                        <div class="h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
                                            <div
                                                class={`h-full rounded-full transition-all duration-300 ${
                                                    dep.status === 'flashing'
                                                        ? 'bg-amber-400'
                                                        : dep.status === 'rebooting'
                                                          ? 'bg-violet-400'
                                                          : 'bg-cyan-400'
                                                }`}
                                                style={`width: ${Math.max(dep.status === 'pending' ? 8 : 5, Math.min(100, dep.progress))}%`}
                                            ></div>
                                        </div>
                                        <div class="flex justify-between font-mono text-[10px] text-zinc-500">
                                            <span>{dep.status}</span>
                                            <span>{Math.round(dep.progress)}%</span>
                                        </div>
                                    </div>
                                {:else if dep.status === 'failed' && dep.error_message}
                                    <p class="truncate font-mono text-[11px] text-rose-300" title={dep.error_message}>
                                        {dep.error_message}
                                    </p>
                                {:else}
                                    <p class="font-mono text-[10px] text-zinc-500">
                                        Updated {formatRelativeTime(dep.completed_at ?? dep.updated_at)}
                                    </p>
                                {/if}
                            </div>
                        {/each}
                    </div>
                </div>
            {/if}
        </section>
    </main>
</div>

<RegisterDeviceModal
    open={registerOpen}
    fleets={availableFleets}
    onClose={() => (registerOpen = false)}
    onCreated={handleDeviceCreated}
/>

<UploadReleaseModal
    open={uploadReleaseOpen}
    fleets={availableFleets}
    defaultFleet={selectedFleet || 'default'}
    onClose={() => (uploadReleaseOpen = false)}
    onUploaded={handleReleaseUploaded}
/>
