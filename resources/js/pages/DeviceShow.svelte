<script lang="ts">
    import { Link, router } from '@inertiajs/svelte';
    import EventFirehose from '@/components/EventFirehose.svelte';
    import StatusBadge from '@/components/StatusBadge.svelte';
    import {
        deleteDevice,
        invokeDeviceFunction,
        setDeviceVariable,
        triggerDeviceOta,
        updateDevice,
    } from '@/lib/api';
    import {
        copyToClipboard,
        formatBytes,
        formatRelativeTime,
        formatVariableValue,
        parseVariableInput,
        shortSha,
    } from '@/lib/format';
    import { firmwareMain } from '@/lib/snippets';
    import { TelemetrySocket } from '@/lib/ws';
    import type {
        ConnectionState,
        Device,
        DeviceEvent,
        DeviceShowProps,
        FirmwareRelease,
        FunctionCallResponse,
        OtaDeployment,
        OtaStatus,
        OtaStatusFrame,
        PresenceFrame,
    } from '@/types/deviceos';

    type InvocationRecord = {
        id: string;
        name: string;
        arg: string;
        latencyMs: number;
        timestamp: string;
        result?: FunctionCallResponse;
        error?: string;
    };

    let {
        device,
        variables = {},
        recentEvents = [],
        apiToken,
        releases = [],
        deployments = [],
    }: DeviceShowProps = $props();

    let liveDevice = $state<Device>({} as Device);
    let liveVariables = $state<Record<string, unknown>>({});
    let liveEvents = $state<DeviceEvent[]>([]);
    let liveReleases = $state<FirmwareRelease[]>([]);
    let liveDeployments = $state<OtaDeployment[]>([]);
    let connectionState = $state<ConnectionState>('disconnected');
    let prefixFilter = $state('');
    let firehosePaused = $state(false);
    let socket: TelemetrySocket | null = null;

    // OTA update state
    let selectedReleaseId = $state<string>('');
    let flashingOta = $state(false);
    let otaError = $state<string | null>(null);
    let otaNotice = $state<string | null>(null);

    // Edit device form state
    let editing = $state(false);
    let editName = $state('');
    let editFleet = $state('');
    let editPlatform = $state('');
    let editFirmware = $state('');
    let editMetadataJson = $state('{}');
    let savingDevice = $state(false);
    let editError = $state<string | null>(null);
    let editSuccess = $state<string | null>(null);

    // Delete confirmation state
    let confirmDelete = $state(false);
    let deleting = $state(false);
    let deleteError = $state<string | null>(null);

    // Variables form state
    let varKey = $state('');
    let varValue = $state('');
    let savingVar = $state(false);
    let varError = $state<string | null>(null);
    let varSuccess = $state<string | null>(null);

    // Remote function invocation state
    let fnName = $state('');
    let fnArg = $state('');
    let fnTimeoutMs = $state(10000);
    let invoking = $state(false);
    let invocations = $state<InvocationRecord[]>([]);

    // Copy feedback state
    let copiedUid = $state(false);
    let copiedSnippet = $state(false);

    $effect(() => {
        liveDevice = { ...device };
        editName = device.name;
        editFleet = device.fleet;
        editPlatform = device.platform;
        editFirmware = device.firmware_version;
        editMetadataJson = JSON.stringify(device.metadata ?? {}, null, 2);
        if (!fnName && (device.functions?.length ?? 0) > 0) {
            fnName = device.functions[0];
        }
    });

    $effect(() => {
        liveVariables = { ...device.variables, ...variables };
    });

    $effect(() => {
        liveEvents = recentEvents.slice(0, 200);
    });

    $effect(() => {
        liveReleases = releases.map((r) => ({ ...r }));
        if (!selectedReleaseId && releases.length > 0) {
            const matching = releases.find((r) => r.platform === device.platform);
            selectedReleaseId = String((matching ?? releases[0]).id);
        }
    });

    $effect(() => {
        liveDeployments = deployments.map((d) => ({ ...d }));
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
            onStateChange: (state) => {
                connectionState = state;
            },
            onPresence: (frame: PresenceFrame) => {
                if (frame.device_id === liveDevice.id || frame.uid === liveDevice.uid) {
                    liveDevice = {
                        ...liveDevice,
                        online: frame.online,
                        last_seen_at: new Date().toISOString(),
                    };
                }
            },
            onEvent: (event: DeviceEvent) => {
                if (firehosePaused) {
                    return;
                }
                const matchesDevice =
                    event.source_device_id === liveDevice.id ||
                    event.source_name === liveDevice.name ||
                    event.source_name === liveDevice.uid;
                if (!matchesDevice) {
                    return;
                }
                prependEvent(event);
            },
            onOtaStatus: (frame: OtaStatusFrame) => {
                if (frame.device_id !== liveDevice.id) {
                    return;
                }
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
        socket?.updateSubscription(prefixFilter);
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
            ].slice(0, 25);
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
            liveDeployments = [created, ...liveDeployments].slice(0, 25);
        }

        if (frame.status === 'succeeded') {
            const rel = liveReleases.find((r) => r.id === frame.release_id);
            if (rel) {
                liveDevice = { ...liveDevice, firmware_version: rel.version };
            }
        }
    }

    const releaseById = $derived.by(() => {
        const map = new Map<number, FirmwareRelease>();
        for (const r of liveReleases) {
            map.set(r.id, r);
        }
        return map;
    });

    const sortedReleases = $derived.by(() => {
        return [...liveReleases].sort((a, b) => {
            const aMatch = a.platform === liveDevice.platform ? 0 : 1;
            const bMatch = b.platform === liveDevice.platform ? 0 : 1;
            if (aMatch !== bMatch) {
                return aMatch - bMatch;
            }
            return b.id - a.id;
        });
    });

    const latestDeployment = $derived(liveDeployments[0] ?? null);

    const isDeploymentActive = $derived(
        latestDeployment !== null &&
            (latestDeployment.status === 'pending' ||
                latestDeployment.status === 'downloading' ||
                latestDeployment.status === 'flashing' ||
                latestDeployment.status === 'rebooting'),
    );

    const otaStages: { key: OtaStatus; label: string }[] = [
        { key: 'downloading', label: 'Downloading' },
        { key: 'flashing', label: 'Flashing' },
        { key: 'rebooting', label: 'Rebooting' },
        { key: 'succeeded', label: 'Succeeded' },
    ];

    function otaStageRank(status: OtaStatus): number {
        switch (status) {
            case 'pending':
                return 0;
            case 'downloading':
                return 1;
            case 'flashing':
                return 2;
            case 'rebooting':
                return 3;
            case 'succeeded':
                return 4;
            case 'failed':
                return -1;
        }
    }

    async function handleFlashOta(e: SubmitEvent) {
        e.preventDefault();
        const releaseId = Number(selectedReleaseId);
        if (!releaseId) {
            otaError = 'Select a firmware release to flash.';
            return;
        }

        flashingOta = true;
        otaError = null;
        otaNotice = null;

        try {
            const res = await triggerDeviceOta(apiToken, liveDevice.id, releaseId);
            if (res.deployment) {
                liveDeployments = [
                    res.deployment,
                    ...liveDeployments.filter((d) => d.id !== res.deployment.id),
                ].slice(0, 25);
            }
            const rel = releaseById.get(releaseId);
            const versionLabel = rel ? `v${rel.version}` : `release #${releaseId}`;
            otaNotice = res.dispatched
                ? `Dispatched OTA ${versionLabel} to ${liveDevice.name}.`
                : `Queued OTA ${versionLabel} — device is offline and will flash on reconnect.`;
        } catch (err) {
            otaError = err instanceof Error ? err.message : 'Failed to trigger OTA update';
        } finally {
            flashingOta = false;
        }
    }

    const variableEntries = $derived(
        Object.entries(liveVariables).sort(([a], [b]) => a.localeCompare(b)),
    );

    const declaredFunctions = $derived(liveDevice.functions ?? []);

    const origin = $derived(typeof window !== 'undefined' ? window.location.origin : 'http://localhost:8000');

    const firmwareSnippet = $derived(
        firmwareMain({ serverUrl: origin, variables: liveVariables, functions: declaredFunctions }),
    );

    const appSnippet = $derived.by(() => {
        const fn = declaredFunctions[0] ?? 'ping';
        return `import { DeviceOS } from '@diy-deviceos/sdk';

// Use an app token (atom tokens create my-app --scope fleet), not the device token.
const atom = new DeviceOS({
  baseUrl: '${origin}',
  token: process.env.ATOM_TOKEN!,
});

const variables = await atom.variables.getAll(${liveDevice.id});
const result = await atom.functions.call(${liveDevice.id}, ${JSON.stringify(fn)}, '');

atom.subscribe('', (event) => {
  if (event.source_device_id === ${liveDevice.id}) {
    console.log(event.name, event.data);
  }
}, { fleet: ${JSON.stringify(liveDevice.fleet || 'default')} });`;
    });

    let activeSnippet = $state<'firmware' | 'app'>('firmware');

    async function handleSaveDevice(e: SubmitEvent) {
        e.preventDefault();
        editError = null;
        editSuccess = null;

        let parsedMetadata: Record<string, unknown> = {};
        if (editMetadataJson.trim()) {
            try {
                const parsed: unknown = JSON.parse(editMetadataJson);
                if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
                    editError = 'Metadata must be a valid JSON object.';
                    return;
                }
                parsedMetadata = parsed as Record<string, unknown>;
            } catch {
                editError = 'Metadata contains invalid JSON.';
                return;
            }
        }

        savingDevice = true;
        try {
            const res = await updateDevice(apiToken, liveDevice.id, {
                name: editName.trim(),
                fleet: editFleet.trim(),
                platform: editPlatform.trim(),
                firmware_version: editFirmware.trim(),
                metadata: parsedMetadata,
            });
            liveDevice = { ...liveDevice, ...res.device };
            editSuccess = 'Device updated.';
            editing = false;
            setTimeout(() => {
                editSuccess = null;
            }, 2500);
        } catch (err) {
            editError = err instanceof Error ? err.message : 'Failed to update device';
        } finally {
            savingDevice = false;
        }
    }

    async function handleDeleteDevice() {
        deleting = true;
        deleteError = null;
        try {
            await deleteDevice(apiToken, liveDevice.id);
            router.visit('/');
        } catch (err) {
            deleteError = err instanceof Error ? err.message : 'Failed to delete device';
            deleting = false;
        }
    }

    async function handleSetVariable(e: SubmitEvent) {
        e.preventDefault();
        const key = varKey.trim();
        if (!key) {
            varError = 'Variable key is required.';
            return;
        }

        savingVar = true;
        varError = null;
        varSuccess = null;

        try {
            const parsedValue = parseVariableInput(varValue);
            const res = await setDeviceVariable(apiToken, liveDevice.id, key, parsedValue);
            liveVariables = { ...liveVariables, [res.key ?? key]: res.value ?? parsedValue };
            varSuccess = `Saved "${key}"`;
            varKey = '';
            varValue = '';
            setTimeout(() => {
                varSuccess = null;
            }, 2500);
        } catch (err) {
            varError = err instanceof Error ? err.message : 'Failed to update variable';
        } finally {
            savingVar = false;
        }
    }

    function prefillVariable(key: string, value: unknown) {
        varKey = key;
        varValue = typeof value === 'string' ? value : JSON.stringify(value);
    }

    async function handleInvokeFunction(e: SubmitEvent) {
        e.preventDefault();
        const targetFn = fnName.trim();
        if (!targetFn) {
            return;
        }

        invoking = true;
        const startedAt = performance.now();
        const recordId = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;

        try {
            const result = await invokeDeviceFunction(
                apiToken,
                liveDevice.id,
                targetFn,
                fnArg,
                fnTimeoutMs,
            );
            const latencyMs = Math.round(performance.now() - startedAt);
            invocations = [
                {
                    id: recordId,
                    name: targetFn,
                    arg: fnArg,
                    latencyMs,
                    timestamp: new Date().toLocaleTimeString(),
                    result,
                    error: result.error,
                },
                ...invocations,
            ].slice(0, 10);
        } catch (err) {
            const latencyMs = Math.round(performance.now() - startedAt);
            invocations = [
                {
                    id: recordId,
                    name: targetFn,
                    arg: fnArg,
                    latencyMs,
                    timestamp: new Date().toLocaleTimeString(),
                    error: err instanceof Error ? err.message : 'Function invocation failed',
                },
                ...invocations,
            ].slice(0, 10);
        } finally {
            invoking = false;
        }
    }

    async function handleCopyUid() {
        copiedUid = await copyToClipboard(liveDevice.uid);
        if (copiedUid) {
            setTimeout(() => {
                copiedUid = false;
            }, 1800);
        }
    }

    async function handleCopySnippet() {
        copiedSnippet = await copyToClipboard(activeSnippet === 'firmware' ? firmwareSnippet : appSnippet);
        if (copiedSnippet) {
            setTimeout(() => {
                copiedSnippet = false;
            }, 1800);
        }
    }
</script>

<svelte:head>
    <title>{liveDevice.name || 'Device'} — DIY DeviceOS</title>
</svelte:head>

<div class="min-h-screen bg-zinc-950 text-zinc-100">
    <header class="sticky top-0 z-30 border-b border-zinc-800/90 bg-zinc-950/90 backdrop-blur-md">
        <div class="mx-auto flex max-w-[1440px] flex-wrap items-center justify-between gap-3 px-4 py-3.5 sm:px-6">
            <div class="flex items-center gap-3 min-w-0">
                <Link
                    href="/"
                    class="inline-flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-1.5 font-mono text-xs text-zinc-300 transition hover:border-zinc-700 hover:text-zinc-100"
                >
                    ← Fleet
                </Link>
                <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-2.5">
                        <h1 class="truncate text-base font-semibold tracking-tight text-zinc-100">
                            {liveDevice.name}
                        </h1>
                        <StatusBadge kind="device" online={liveDevice.online} />
                    </div>
                    <div class="mt-0.5 flex flex-wrap items-center gap-2 font-mono text-[11px] text-zinc-500">
                        <button
                            type="button"
                            onclick={handleCopyUid}
                            class="hover:text-cyan-300 transition cursor-pointer"
                            title="Copy UID"
                        >
                            {liveDevice.uid} {copiedUid ? '(copied)' : ''}
                        </button>
                        <span>·</span>
                        <span>fleet:{liveDevice.fleet || 'default'}</span>
                        <span>·</span>
                        <span>{liveDevice.platform}</span>
                        <span>·</span>
                        <span>v{liveDevice.firmware_version}</span>
                        <span>·</span>
                        <span>seen {formatRelativeTime(liveDevice.last_seen_at)}</span>
                    </div>
                </div>
            </div>

            <div class="flex flex-wrap items-center gap-2">
                <StatusBadge kind="connection" state={connectionState} compact />
                <button
                    type="button"
                    onclick={() => (editing = !editing)}
                    class={`rounded-lg border px-3 py-1.5 text-xs font-medium transition cursor-pointer ${
                        editing
                            ? 'border-cyan-500/40 bg-cyan-500/15 text-cyan-300'
                            : 'border-zinc-800 bg-zinc-900 text-zinc-200 hover:border-zinc-700'
                    }`}
                >
                    {editing ? 'Close Edit' : 'Edit Device'}
                </button>
                {#if !confirmDelete}
                    <button
                        type="button"
                        onclick={() => (confirmDelete = true)}
                        class="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 cursor-pointer"
                    >
                        Delete
                    </button>
                {:else}
                    <div class="flex items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-950/60 px-2.5 py-1">
                        <span class="font-mono text-[11px] text-rose-200">Confirm?</span>
                        <button
                            type="button"
                            disabled={deleting}
                            onclick={handleDeleteDevice}
                            class="rounded bg-rose-500 px-2 py-0.5 text-xs font-semibold text-white hover:bg-rose-400 disabled:opacity-50 cursor-pointer"
                        >
                            {deleting ? '…' : 'Yes'}
                        </button>
                        <button
                            type="button"
                            onclick={() => (confirmDelete = false)}
                            class="rounded bg-zinc-800 px-2 py-0.5 text-xs text-zinc-300 hover:bg-zinc-700 cursor-pointer"
                        >
                            No
                        </button>
                    </div>
                {/if}
            </div>
        </div>
    </header>

    <main class="mx-auto max-w-[1440px] px-4 py-6 sm:px-6 space-y-6">
        {#if deleteError}
            <div class="rounded-lg border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-300">
                {deleteError}
            </div>
        {/if}
        {#if editSuccess}
            <div class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-300">
                {editSuccess}
            </div>
        {/if}

        {#if editing}
            <form
                onsubmit={handleSaveDevice}
                class="rounded-xl border border-cyan-500/30 bg-zinc-900/80 p-5 space-y-4"
            >
                <div class="flex items-center justify-between">
                    <h2 class="font-mono text-xs uppercase tracking-wider text-cyan-300">
                        Edit Device Configuration &amp; Metadata
                    </h2>
                    <span class="font-mono text-[11px] text-zinc-500">PATCH /api/v1/devices/{liveDevice.id}</span>
                </div>

                <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
                    <div>
                        <label for="edit-name" class="block text-xs text-zinc-400">Name</label>
                        <input
                            id="edit-name"
                            type="text"
                            bind:value={editName}
                            required
                            class="mt-1 w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-xs text-zinc-100 focus:border-cyan-500/60 focus:outline-none"
                        />
                    </div>
                    <div>
                        <label for="edit-fleet" class="block text-xs text-zinc-400">Fleet</label>
                        <input
                            id="edit-fleet"
                            type="text"
                            bind:value={editFleet}
                            class="mt-1 w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-xs text-zinc-100 focus:border-cyan-500/60 focus:outline-none"
                        />
                    </div>
                    <div>
                        <label for="edit-platform" class="block text-xs text-zinc-400">Platform</label>
                        <input
                            id="edit-platform"
                            type="text"
                            bind:value={editPlatform}
                            class="mt-1 w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-xs text-zinc-100 focus:border-cyan-500/60 focus:outline-none"
                        />
                    </div>
                    <div>
                        <label for="edit-fw" class="block text-xs text-zinc-400">Firmware Version</label>
                        <input
                            id="edit-fw"
                            type="text"
                            bind:value={editFirmware}
                            class="mt-1 w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-xs text-zinc-100 focus:border-cyan-500/60 focus:outline-none"
                        />
                    </div>
                </div>

                <div>
                    <label for="edit-meta" class="block text-xs text-zinc-400">Metadata (JSON object)</label>
                    <textarea
                        id="edit-meta"
                        rows="3"
                        bind:value={editMetadataJson}
                        class="mt-1 w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-xs text-zinc-100 focus:border-cyan-500/60 focus:outline-none"
                    ></textarea>
                </div>

                {#if editError}
                    <p class="rounded border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
                        {editError}
                    </p>
                {/if}

                <div class="flex justify-end gap-2">
                    <button
                        type="button"
                        onclick={() => (editing = false)}
                        class="rounded-lg border border-zinc-700 bg-zinc-800 px-3.5 py-1.5 text-xs text-zinc-300 hover:bg-zinc-700 cursor-pointer"
                    >
                        Cancel
                    </button>
                    <button
                        type="submit"
                        disabled={savingDevice}
                        class="rounded-lg bg-cyan-400 px-4 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-cyan-300 disabled:opacity-50 cursor-pointer"
                    >
                        {savingDevice ? 'Saving…' : 'Save Changes'}
                    </button>
                </div>
            </form>
        {/if}

        <div class="grid grid-cols-1 gap-6 lg:grid-cols-12 items-start">
            <div class="lg:col-span-6 space-y-6">
                <!-- Over-the-Air (OTA) Updates Panel -->
                <section class="rounded-xl border border-zinc-800 bg-zinc-900/70 overflow-hidden">
                    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800 bg-zinc-900/90 px-4 py-3">
                        <div>
                            <div class="flex items-center gap-2">
                                <h2 class="text-sm font-semibold text-zinc-100">Over-the-Air (OTA) Updates</h2>
                                <span class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-cyan-300">
                                    v{liveDevice.firmware_version || '0.0.0'}
                                </span>
                            </div>
                            <p class="mt-0.5 text-xs text-zinc-500">
                                Flash firmware releases via <span class="font-mono">POST /devices/{liveDevice.id}/ota</span>
                            </p>
                        </div>
                        {#if latestDeployment}
                            <StatusBadge
                                kind="ota"
                                status={latestDeployment.status}
                                progress={latestDeployment.progress}
                                compact
                            />
                        {/if}
                    </div>

                    <div class="p-4 space-y-4">
                        {#if sortedReleases.length === 0}
                            <div class="rounded-lg border border-zinc-800/80 bg-zinc-950/60 px-4 py-5 text-center">
                                <p class="font-mono text-xs text-zinc-400">
                                    No firmware releases available yet.
                                </p>
                                <p class="mt-1 text-xs text-zinc-500">
                                    Upload a <span class="font-mono">.bin</span> release from the
                                    <Link href="/" class="text-cyan-400 hover:text-cyan-300 underline underline-offset-2">
                                        Fleet Dashboard
                                    </Link>
                                    to flash this device over the air.
                                </p>
                            </div>
                        {:else}
                            <form onsubmit={handleFlashOta} class="space-y-2.5">
                                <label for="ota-release-select" class="block font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                                    Target Firmware Release
                                </label>
                                <div class="flex flex-col gap-2 sm:flex-row">
                                    <select
                                        id="ota-release-select"
                                        bind:value={selectedReleaseId}
                                        class="flex-1 rounded-md border border-zinc-800 bg-zinc-950 px-2.5 py-2 font-mono text-xs text-zinc-100 focus:border-cyan-500/60 focus:outline-none"
                                    >
                                        {#each sortedReleases as rel (rel.id)}
                                            <option value={String(rel.id)}>
                                                v{rel.version} · {rel.platform}{rel.platform === liveDevice.platform ? ' ★' : ''} · {formatBytes(rel.size_bytes)} — {rel.filename}
                                            </option>
                                        {/each}
                                    </select>
                                    <button
                                        type="submit"
                                        disabled={flashingOta || !selectedReleaseId}
                                        class="shrink-0 rounded-md bg-cyan-400 px-4 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:opacity-50 cursor-pointer"
                                    >
                                        {flashingOta ? 'Flashing…' : 'Flash OTA'}
                                    </button>
                                </div>
                                {#if selectedReleaseId}
                                    {@const chosen = releaseById.get(Number(selectedReleaseId))}
                                    {#if chosen}
                                        <p class="font-mono text-[11px] text-zinc-500">
                                            sha256:{shortSha(chosen.sha256)} · fleet:{chosen.fleet || 'default'}
                                            {#if chosen.notes}
                                                · {chosen.notes}
                                            {/if}
                                        </p>
                                    {/if}
                                {/if}
                            </form>
                        {/if}

                        {#if otaNotice}
                            <p class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-300">
                                {otaNotice}
                            </p>
                        {/if}

                        {#if otaError}
                            <p class="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
                                {otaError}
                            </p>
                        {/if}

                        {#if latestDeployment}
                            {@const activeRel = releaseById.get(latestDeployment.release_id)}
                            {@const rank = otaStageRank(latestDeployment.status)}
                            {@const clampedPct = Math.max(
                                latestDeployment.status === 'succeeded'
                                    ? 100
                                    : latestDeployment.status === 'pending'
                                      ? 6
                                      : 4,
                                Math.min(100, latestDeployment.progress),
                            )}
                            <div
                                class={`rounded-lg border p-3.5 space-y-3 ${
                                    latestDeployment.status === 'failed'
                                        ? 'border-rose-500/30 bg-rose-500/5'
                                        : latestDeployment.status === 'succeeded'
                                          ? 'border-emerald-500/30 bg-emerald-500/5'
                                          : 'border-cyan-500/30 bg-cyan-500/5'
                                }`}
                            >
                                <div class="flex items-center justify-between gap-2">
                                    <div class="font-mono text-xs">
                                        <span class="text-zinc-400">Deployment #{latestDeployment.id}</span>
                                        <span class="mx-1.5 text-zinc-600">→</span>
                                        <span class="font-semibold text-zinc-100">
                                            {activeRel ? `v${activeRel.version}` : `release #${latestDeployment.release_id}`}
                                        </span>
                                    </div>
                                    <span class="font-mono text-xs font-semibold text-zinc-200">
                                        {Math.round(latestDeployment.status === 'succeeded' ? 100 : latestDeployment.progress)}%
                                    </span>
                                </div>

                                <div class="relative h-2.5 w-full overflow-hidden rounded-full bg-zinc-800/90">
                                    <div
                                        class={`relative h-full overflow-hidden rounded-full transition-all duration-300 ${
                                            latestDeployment.status === 'failed'
                                                ? 'bg-rose-500'
                                                : latestDeployment.status === 'succeeded'
                                                  ? 'bg-emerald-400'
                                                  : latestDeployment.status === 'flashing'
                                                    ? 'bg-amber-400'
                                                    : latestDeployment.status === 'rebooting'
                                                      ? 'bg-violet-400'
                                                      : 'bg-cyan-400'
                                        }`}
                                        style={`width: ${clampedPct}%`}
                                    >
                                        {#if isDeploymentActive}
                                            <span class="ota-progress-shimmer absolute inset-y-0 left-0 w-1/2 bg-gradient-to-r from-transparent via-white/35 to-transparent"></span>
                                        {/if}
                                    </div>
                                </div>

                                <div class="grid grid-cols-4 gap-1.5 font-mono text-[10px]">
                                    {#each otaStages as stage, idx (stage.key)}
                                        {@const stepRank = idx + 1}
                                        {@const reached = rank >= stepRank}
                                        {@const current = latestDeployment.status === stage.key}
                                        <div
                                            class={`rounded px-2 py-1 text-center border transition-colors ${
                                                latestDeployment.status === 'failed'
                                                    ? 'border-zinc-800 bg-zinc-900/60 text-zinc-500'
                                                    : current
                                                      ? 'border-cyan-500/50 bg-cyan-500/15 text-cyan-200 font-semibold'
                                                      : reached
                                                        ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
                                                        : 'border-zinc-800/80 bg-zinc-950/50 text-zinc-600'
                                            }`}
                                        >
                                            {stage.label}
                                        </div>
                                    {/each}
                                </div>

                                {#if latestDeployment.status === 'failed' && latestDeployment.error_message}
                                    <p class="font-mono text-xs text-rose-300">
                                        error: {latestDeployment.error_message}
                                    </p>
                                {/if}
                            </div>
                        {/if}

                        {#if liveDeployments.length > 0}
                            <div class="space-y-2 pt-2 border-t border-zinc-800/80">
                                <p class="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                                    Recent OTA History ({liveDeployments.length})
                                </p>
                                <div class="divide-y divide-zinc-800/70 rounded-lg border border-zinc-800/80 bg-zinc-950/50 overflow-hidden">
                                    {#each liveDeployments.slice(0, 8) as dep (dep.id)}
                                        {@const rel = releaseById.get(dep.release_id)}
                                        <div class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 font-mono text-xs">
                                            <div class="min-w-0">
                                                <span class="text-zinc-200">
                                                    {rel ? `v${rel.version}` : `release #${dep.release_id}`}
                                                </span>
                                                {#if rel}
                                                    <span class="ml-1.5 text-[11px] text-zinc-500">{rel.platform}</span>
                                                {/if}
                                                {#if dep.status === 'failed' && dep.error_message}
                                                    <p class="mt-0.5 truncate text-[11px] text-rose-300" title={dep.error_message}>
                                                        {dep.error_message}
                                                    </p>
                                                {/if}
                                            </div>
                                            <div class="flex items-center gap-2.5 shrink-0">
                                                <StatusBadge
                                                    kind="ota"
                                                    status={dep.status}
                                                    progress={dep.progress}
                                                    compact
                                                />
                                                <span class="text-[11px] text-zinc-500">
                                                    {formatRelativeTime(dep.completed_at ?? dep.updated_at)}
                                                </span>
                                            </div>
                                        </div>
                                    {/each}
                                </div>
                            </div>
                        {/if}
                    </div>
                </section>

                <!-- Variables Panel -->
                <section class="rounded-xl border border-zinc-800 bg-zinc-900/70 overflow-hidden">
                    <div class="flex items-center justify-between border-b border-zinc-800 bg-zinc-900/90 px-4 py-3">
                        <div>
                            <div class="flex items-center gap-2">
                                <h2 class="text-sm font-semibold text-zinc-100">Device Variables</h2>
                                <span class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                                    {variableEntries.length}
                                </span>
                            </div>
                            <p class="mt-0.5 text-xs text-zinc-500">
                                Inspect or set key/value state via <span class="font-mono">PUT /variables/:key</span>
                            </p>
                        </div>
                    </div>

                    <div class="divide-y divide-zinc-800/70">
                        {#if variableEntries.length === 0}
                            <div class="px-4 py-8 text-center font-mono text-xs text-zinc-500">
                                No variables reported yet.
                            </div>
                        {:else}
                            {#each variableEntries as [key, value] (key)}
                                <div class="flex items-start justify-between gap-3 px-4 py-2.5 hover:bg-zinc-800/30">
                                    <button
                                        type="button"
                                        onclick={() => prefillVariable(key, value)}
                                        class="text-left font-mono text-xs font-medium text-cyan-300 hover:underline cursor-pointer shrink-0"
                                        title="Click to edit"
                                    >
                                        {key}
                                    </button>
                                    <pre class="overflow-x-auto text-right font-mono text-xs text-emerald-200/90 whitespace-pre-wrap break-all">{formatVariableValue(value)}</pre>
                                </div>
                            {/each}
                        {/if}
                    </div>

                    <form
                        onsubmit={handleSetVariable}
                        class="border-t border-zinc-800 bg-zinc-950/60 p-4 space-y-2.5"
                    >
                        <p class="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                            Set / Update Variable
                        </p>
                        <div class="grid grid-cols-1 gap-2 sm:grid-cols-12">
                            <input
                                type="text"
                                bind:value={varKey}
                                placeholder="key (e.g. target_temp)"
                                required
                                class="sm:col-span-5 rounded-md border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                            />
                            <input
                                type="text"
                                bind:value={varValue}
                                placeholder="value (string, number, bool, JSON)"
                                class="sm:col-span-5 rounded-md border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                            />
                            <button
                                type="submit"
                                disabled={savingVar}
                                class="sm:col-span-2 rounded-md bg-zinc-100 px-3 py-1.5 text-xs font-semibold text-zinc-950 transition hover:bg-white disabled:opacity-50 cursor-pointer"
                            >
                                {savingVar ? '…' : 'Set'}
                            </button>
                        </div>
                        {#if varError}
                            <p class="text-xs text-rose-300">{varError}</p>
                        {/if}
                        {#if varSuccess}
                            <p class="text-xs text-emerald-300">{varSuccess}</p>
                        {/if}
                    </form>
                </section>

                <!-- Remote Functions Panel -->
                <section class="rounded-xl border border-zinc-800 bg-zinc-900/70 overflow-hidden">
                    <div class="border-b border-zinc-800 bg-zinc-900/90 px-4 py-3">
                        <div class="flex items-center gap-2">
                            <h2 class="text-sm font-semibold text-zinc-100">Remote Functions (RPC)</h2>
                            <span class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-cyan-300">
                                {declaredFunctions.length} declared
                            </span>
                        </div>
                        <p class="mt-0.5 text-xs text-zinc-500">
                            Invoke device handlers synchronously via <span class="font-mono">POST /functions/:name</span>
                        </p>
                    </div>

                    <div class="p-4 space-y-4">
                        {#if declaredFunctions.length > 0}
                            <div class="flex flex-wrap gap-1.5">
                                {#each declaredFunctions as fn (fn)}
                                    <button
                                        type="button"
                                        onclick={() => (fnName = fn)}
                                        class={`rounded-md border px-2.5 py-1 font-mono text-xs transition cursor-pointer ${
                                            fnName === fn
                                                ? 'border-cyan-500/50 bg-cyan-500/15 text-cyan-300'
                                                : 'border-zinc-800 bg-zinc-950 text-zinc-300 hover:border-zinc-700'
                                        }`}
                                    >
                                        {fn}()
                                    </button>
                                {/each}
                            </div>
                        {/if}

                        <form onsubmit={handleInvokeFunction} class="space-y-2.5">
                            <div class="grid grid-cols-1 gap-2 sm:grid-cols-12">
                                <input
                                    type="text"
                                    bind:value={fnName}
                                    placeholder="function name"
                                    required
                                    class="sm:col-span-4 rounded-md border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                                />
                                <input
                                    type="text"
                                    bind:value={fnArg}
                                    placeholder="arg string (optional)"
                                    class="sm:col-span-5 rounded-md border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                                />
                                <button
                                    type="submit"
                                    disabled={invoking || !fnName.trim()}
                                    class="sm:col-span-3 rounded-md bg-cyan-400 px-3 py-1.5 text-xs font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:opacity-50 cursor-pointer"
                                >
                                    {invoking ? 'Calling…' : 'Invoke'}
                                </button>
                            </div>
                        </form>

                        {#if invocations.length > 0}
                            <div class="space-y-2 pt-2 border-t border-zinc-800/80">
                                <p class="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                                    Recent Invocations
                                </p>
                                {#each invocations as inv (inv.id)}
                                    <div
                                        class={`rounded-lg border p-3 font-mono text-xs ${
                                            inv.error
                                                ? 'border-rose-500/30 bg-rose-500/5'
                                                : 'border-emerald-500/30 bg-emerald-500/5'
                                        }`}
                                    >
                                        <div class="flex items-center justify-between gap-2">
                                            <span class="text-zinc-100">
                                                {inv.name}({inv.arg ? JSON.stringify(inv.arg) : ''})
                                            </span>
                                            <span class="text-[11px] text-zinc-400">
                                                {inv.latencyMs}ms · {inv.timestamp}
                                            </span>
                                        </div>
                                        {#if inv.error}
                                            <p class="mt-1.5 text-rose-300">error: {inv.error}</p>
                                        {:else if inv.result}
                                            <pre class="mt-1.5 overflow-x-auto text-emerald-300">{formatVariableValue(inv.result.return_value)}</pre>
                                        {/if}
                                    </div>
                                {/each}
                            </div>
                        {/if}
                    </div>
                </section>

                <!-- Code Quick-Start -->
                <section class="rounded-xl border border-zinc-800 bg-zinc-900/70 overflow-hidden">
                    <div class="flex items-center justify-between border-b border-zinc-800 bg-zinc-900/90 px-4 py-3">
                        <div>
                            <h2 class="text-sm font-semibold text-zinc-100">Code Quick-Start</h2>
                            <div class="mt-1 flex items-center gap-1">
                                {#each [['firmware', 'Firmware · PlatformIO'], ['app', 'App · TypeScript SDK']] as const as [key, label] (key)}
                                    <button
                                        type="button"
                                        onclick={() => (activeSnippet = key)}
                                        class={`rounded-md px-2 py-0.5 font-mono text-[11px] transition cursor-pointer ${
                                            activeSnippet === key
                                                ? 'bg-zinc-800 text-cyan-300'
                                                : 'text-zinc-500 hover:text-zinc-200'
                                        }`}
                                    >
                                        {label}
                                    </button>
                                {/each}
                            </div>
                        </div>
                        <button
                            type="button"
                            onclick={handleCopySnippet}
                            class="rounded-md border border-zinc-700 bg-zinc-800 px-2.5 py-1 font-mono text-xs text-zinc-200 hover:border-zinc-600 hover:bg-zinc-700 cursor-pointer"
                        >
                            {copiedSnippet ? 'Copied!' : 'Copy'}
                        </button>
                    </div>
                    <p class="border-b border-zinc-800/70 px-4 py-2 text-[11px] text-zinc-500">
                        {activeSnippet === 'firmware'
                            ? 'Runs on the device: variables, functions, and OTA via the C++ firmware SDK.'
                            : 'Runs in your own app or website to read and control this device.'}
                    </p>
                    <pre class="telemetry-scroll overflow-x-auto bg-zinc-950/80 p-4 font-mono text-[11px] leading-relaxed text-zinc-200">{activeSnippet === 'firmware' ? firmwareSnippet : appSnippet}</pre>
                </section>
            </div>

            <div class="lg:col-span-6">
                <EventFirehose
                    events={liveEvents}
                    {apiToken}
                    {connectionState}
                    prefix={prefixFilter}
                    paused={firehosePaused}
                    title="Device Event Stream"
                    subtitle={`Filtered to ${liveDevice.name} (${liveDevice.uid})`}
                    defaultFleet={liveDevice.fleet || 'default'}
                    maxHeightClass="h-[640px]"
                    onPrefixChange={(val) => (prefixFilter = val)}
                    onTogglePause={() => (firehosePaused = !firehosePaused)}
                    onClear={() => (liveEvents = [])}
                    onPublished={(ev) => prependEvent(ev)}
                />
            </div>
        </div>
    </main>
</div>
