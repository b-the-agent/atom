<script lang="ts">
    import { inertia, router } from '@inertiajs/svelte';
    import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
    import PencilIcon from '@lucide/svelte/icons/pencil';
    import RainbowIcon from '@lucide/svelte/icons/rainbow';
    import RefreshCwIcon from '@lucide/svelte/icons/refresh-cw';
    import Trash2Icon from '@lucide/svelte/icons/trash-2';
    import { createConfirm } from '@ui-sdk/svelte/alert-dialog';
    import { Button } from '@ui-sdk/svelte/button';
    import { Checkbox, CheckboxIndicator } from '@ui-sdk/svelte/checkbox';
    import { Field, FieldDescription, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { Menu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from '@ui-sdk/svelte/menu';
    import { Progress, ProgressIndicator, ProgressTrack } from '@ui-sdk/svelte/progress';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/svelte/tabs';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import { toast } from '@ui-sdk/svelte/toast';
    import { Toggle, ToggleIcon } from '@ui-sdk/svelte/toggle';
    import CodeBlock from '@/components/CodeBlock.svelte';
    import ConfirmDialog, { type ConfirmRequest } from '@/components/ConfirmDialog.svelte';
    import CopyButton from '@/components/CopyButton.svelte';
    import DeviceControls from '@/components/DeviceControls.svelte';
    import DeviceInfo from '@/components/DeviceInfo.svelte';
    import DeviceScreenPanel from '@/components/DeviceScreenPanel.svelte';
    import DeviceTelemetry from '@/components/DeviceTelemetry.svelte';
    import EventStream from '@/components/EventStream.svelte';
    import PageHeader from '@/components/PageHeader.svelte';
    import Status, { otaTone, type Tone } from '@/components/Status.svelte';
    import VitalsPanel from '@/components/VitalsPanel.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import {
        ApiError,
        applyOtaDeployment,
        deleteDevice,
        invokeDeviceFunction,
        listDeviceCommands,
        listDeviceScreens,
        listDeviceVitals,
        readDeviceVariable,
        requestDeviceVitals,
        sendDeviceCommand,
        setDeviceSignal,
        setDeviceVariable,
        lockDeviceFirmware,
        setDeviceApproval,
        triggerDeviceOta,
        unlockDeviceFirmware,
        updateDevice,
    } from '@/lib/api';
    import {
        formatBytes,
        formatRelativeTime,
        formatVariableValue,
        parseVariableInput,
        shortSha,
    } from '@/lib/format';
    import { fleetHref } from '@/lib/fleets';
    import { applyOtaFrame, isOtaActive, otaLabel } from '@/lib/ota';
    import { firmwareMain } from '@/lib/snippets';
    import type { DeviceScreen } from '@/lib/screen';
    import { TelemetrySocket } from '@/lib/ws';
    import type {
        ConnectionState,
        Device,
        DeviceCommand,
        DeviceCommandRecord,
        DeviceCommandStatus,
        DeviceEvent,
        DeviceShowProps,
        DeviceVital,
        FirmwareRelease,
        OtaDeployment,
        OtaStatus,
        VitalsPayload,
    } from '@/types/atom';

    type Invocation = {
        id: string;
        name: string;
        arg: string;
        latencyMs: number;
        time: string;
        value?: string;
        error?: string;
    };

    let {
        device,
        variables = {},
        recentEvents = [],
        releases = [],
        deployments = [],
        fleet,
    }: DeviceShowProps = $props();

    let liveDevice = $state<Device>({} as Device);
    let liveVariables = $state<Record<string, unknown>>({});
    let liveEvents = $state<DeviceEvent[]>([]);
    let liveReleases = $state<FirmwareRelease[]>([]);
    let liveDeployments = $state<OtaDeployment[]>([]);
    let connectionState = $state<ConnectionState>('disconnected');
    let prefixFilter = $state('');
    let streamPaused = $state(false);
    let socket: TelemetrySocket | null = null;

    let selectedReleaseId = $state<string | null>(null);
    let flashing = $state(false);
    let locking = $state(false);
    let deciding = $state(false);
    let forceFlash = $state(false);

    let screens = $state<DeviceScreen[]>([]);

    let commands = $state<DeviceCommandRecord[]>([]);
    let vitals = $state<DeviceVital[]>([]);
    let vitalsLoading = $state(true);
    let vitalsRefreshing = $state(false);
    let vitalsTimer: ReturnType<typeof setTimeout> | null = null;

    let signaling = $state(false);
    let signalPending = $state(false);

    type VariableRead = { cached: boolean; at: string };
    let variableReads = $state<Record<string, VariableRead>>({});
    let readingVariable = $state<string | null>(null);

    let editing = $state(false);
    let editName = $state('');
    let editFleet = $state('');
    let editPlatform = $state('');
    let editFirmware = $state('');
    let editMetadataJson = $state('{}');
    let editTags = $state('');
    let applyingId = $state<number | null>(null);
    let saving = $state(false);
    let editError = $state<string | null>(null);

    let varKey = $state('');
    let varValue = $state('');
    let savingVar = $state(false);
    let varError = $state<string | null>(null);

    let fnArgs = $state<Record<string, string>>({});
    let customFn = $state('');
    let customArg = $state('');
    let invocations = $state<Invocation[]>([]);

    const confirm = createConfirm<ConfirmRequest>();

    $effect(() => {
        const id = device.id;
        listDeviceScreens(id)
            .then((result) => {
                if (id === device.id) screens = result.screens;
            })
            .catch(() => {});
    });

    function applyScreen(screen: DeviceScreen) {
        const i = screens.findIndex((s) => s.display === screen.display);
        screens = i < 0 ? [...screens, screen] : screens.with(i, screen);
    }

    $effect(() => {
        liveDevice = { ...device };
        editName = device.name;
        editFleet = device.fleet;
        editPlatform = device.platform;
        editFirmware = device.firmware_version;
        editMetadataJson = JSON.stringify(device.metadata ?? {}, null, 2);
        editTags = (device.tags ?? []).join(', ');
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
        const ws = new TelemetrySocket({
            prefix: prefixFilter,
            onStateChange: (state) => {
                connectionState = state;
            },
            onPresence: (frame) => {
                if (frame.device_id === liveDevice.id || frame.uid === liveDevice.uid) {
                    liveDevice = {
                        ...liveDevice,
                        online: frame.online,
                        last_seen_at: new Date().toISOString(),
                        ...(frame.online ? { sleeping_until: null } : {}),
                    };
                    if (!frame.online) {
                        signaling = false;
                    }
                }
            },
            onEvent: (event) => {
                const fromDevice =
                    event.source_device_id === liveDevice.id ||
                    event.source_name === liveDevice.name ||
                    event.source_name === liveDevice.uid;
                if (fromDevice && event.name === 'atom/device/diagnostics/update') {
                    addVital(event);
                } else if (fromDevice && event.name === 'atom/status/safe-mode') {
                    liveDevice = { ...liveDevice, safe_mode: true };
                } else if (fromDevice && event.name === 'atom/device/command') {
                    applyCommandEvent(event);
                } else if (fromDevice && event.name === 'atom/device/last_reset') {
                    liveDevice = { ...liveDevice, last_reset_reason: event.data.split(',')[0].trim() };
                }
                if (streamPaused) {
                    return;
                }
                if (fromDevice) {
                    prependEvent(event);
                }
            },
            onInfo: (frame) => {
                if (frame.device_id === liveDevice.id) {
                    liveDevice = { ...liveDevice, info: frame.info, info_updated_at: frame.updated_at };
                }
            },
            onDeviceUpdate: (frame) => {
                if (frame.device_id !== liveDevice.id) {
                    return;
                }
                if (frame.variables) {
                    liveVariables = { ...liveVariables, ...frame.variables };
                }
                if (frame.screen) {
                    applyScreen(frame.screen);
                }
                if (frame.functions || frame.components) {
                    liveDevice = {
                        ...liveDevice,
                        functions: frame.functions ?? liveDevice.functions,
                        components: frame.components ?? liveDevice.components,
                    };
                }
            },
            onOtaStatus: (frame) => {
                if (frame.device_id !== liveDevice.id) {
                    return;
                }
                liveDeployments = applyOtaFrame(liveDeployments, frame, 25);
                if (frame.status === 'succeeded') {
                    const release = liveReleases.find((r) => r.id === frame.release_id);
                    if (release) {
                        liveDevice = { ...liveDevice, firmware_version: release.version };
                    }
                }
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

    $effect(() => {
        void loadVitals(device.id);
        return () => {
            if (vitalsTimer !== null) {
                clearTimeout(vitalsTimer);
            }
        };
    });

    $effect(() => {
        void loadCommands(device.id);
    });

    async function loadCommands(deviceId: number) {
        try {
            commands = await listDeviceCommands(deviceId);
        } catch {
            // Without the history the State panel only shows commands sent from this page.
        }
    }

    const commandNames: Record<DeviceCommand, string> = {
        reset: 'Reset',
        safe_mode: 'Safe mode',
        factory_reset: 'Factory reset',
        setup: 'Setup portal',
        vitals: 'Vitals',
    };

    function applyCommandEvent(event: DeviceEvent) {
        let record: DeviceCommandRecord;
        try {
            record = JSON.parse(event.data) as DeviceCommandRecord;
        } catch {
            return;
        }
        const known = commands.some((c) => c.command_id === record.command_id);
        commands = known
            ? commands.map((c) => (c.command_id === record.command_id ? record : c))
            : [record, ...commands];

        // Vitals requests answer every refresh; the vitals panel already shows their result.
        if (record.command === 'vitals') {
            return;
        }
        const name = commandNames[record.command];
        if (record.status === 'deferred') {
            toast.warning(`${name} is waiting on ${liveDevice.name}`, {
                description: sentence(record.error) || 'The device will run it once it allows it.',
            });
        } else if (record.status === 'failed' || record.status === 'unsupported') {
            toast.error(`${name} did not run on ${liveDevice.name}`, {
                description: sentence(record.error) || undefined,
            });
        }
    }

    // Devices report reasons in lower case, as in "resets are disabled on the device".
    function sentence(text: string): string {
        return text ? text[0].toUpperCase() + text.slice(1) : text;
    }

    // The State panel shows a command until it finishes, and a failure for ten minutes after.
    const shownCommand = $derived.by(() => {
        const latest = commands.find((c) => c.command !== 'vitals');
        if (!latest || latest.status === 'done') {
            return null;
        }
        if (latest.status === 'sent' || latest.status === 'deferred') {
            return latest;
        }
        const age = Date.now() - new Date(latest.updated_at).getTime();
        return age < 10 * 60 * 1000 ? latest : null;
    });

    const commandStatusLabels: Record<DeviceCommandStatus, string> = {
        sent: 'sent',
        deferred: 'waiting',
        done: 'done',
        failed: 'failed',
        unsupported: 'not supported',
    };

    const commandTones: Record<DeviceCommandStatus, Tone> = {
        sent: 'busy',
        deferred: 'warn',
        done: 'live',
        failed: 'danger',
        unsupported: 'danger',
    };

    async function loadVitals(deviceId: number) {
        try {
            vitals = await listDeviceVitals(deviceId, 50);
        } catch {
            // The panel shows its empty state; the page is still usable.
        } finally {
            vitalsLoading = false;
        }
    }

    function addVital(event: DeviceEvent) {
        let payload: VitalsPayload;
        try {
            payload = JSON.parse(event.data) as VitalsPayload;
        } catch {
            return;
        }
        vitals = [
            { id: -event.id, device_id: liveDevice.id, payload, created_at: event.published_at },
            ...vitals,
        ].slice(0, 50);
        vitalsRefreshing = false;
        if (vitalsTimer !== null) {
            clearTimeout(vitalsTimer);
            vitalsTimer = null;
        }
    }

    // The diagnostics event can miss a filtered socket, so re-read the stored rows shortly after asking.
    async function refreshVitals() {
        vitalsRefreshing = true;
        try {
            await requestDeviceVitals(liveDevice.id);
            vitalsTimer = setTimeout(() => {
                vitalsTimer = null;
                void loadVitals(liveDevice.id).then(() => (vitalsRefreshing = false));
            }, 3000);
        } catch (err) {
            vitalsRefreshing = false;
            toast.error('Vitals were not requested', { description: failureReason(err) });
        }
    }

    function failureReason(err: unknown): string {
        if (err instanceof ApiError && err.status === 503) {
            return `${liveDevice.name} is offline. Try again once it reconnects.`;
        }
        return err instanceof Error ? err.message : 'The server did not accept the request.';
    }

    async function toggleSignal(next: boolean) {
        signalPending = true;
        try {
            await setDeviceSignal(liveDevice.id, next);
            signaling = next;
            toast.success(next ? `${liveDevice.name} is signaling` : `${liveDevice.name} stopped signaling`);
        } catch (err) {
            toast.error('Signal was not sent', { description: failureReason(err) });
        } finally {
            signalPending = false;
        }
    }

    const commandConfirmations: Partial<Record<DeviceCommand, () => ConfirmRequest>> = {
        safe_mode: () => ({
            title: `Restart ${liveDevice.name} in safe mode?`,
            description:
                'The device restarts without running its application. It stays connected for updates and commands until its next normal reset.',
            action: 'Enter safe mode',
        }),
        factory_reset: () => ({
            title: `Factory reset ${liveDevice.name}?`,
            description:
                'The device clears its saved Wi-Fi and cloud credentials, then restarts. It cannot reconnect until it is set up again.',
            action: 'Factory reset',
            destructive: true,
        }),
    };


    async function runCommand(command: DeviceCommand) {
        const request = commandConfirmations[command]?.();
        if (request && !(await confirm(request))) {
            return;
        }
        try {
            const sent = await sendDeviceCommand(liveDevice.id, command);
            if (!commands.some((c) => c.command_id === sent.command_id)) {
                const now = new Date().toISOString();
                commands = [
                    {
                        id: 0,
                        device_id: liveDevice.id,
                        command_id: sent.command_id,
                        command,
                        status: sent.status,
                        error: '',
                        completed_at: null,
                        created_at: now,
                        updated_at: now,
                    },
                    ...commands,
                ];
            }
            toast.success(`Sent ${commandNames[command].toLowerCase()} to ${liveDevice.name}`);
        } catch (err) {
            toast.error('Command was not sent', { description: failureReason(err) });
        }
    }

    async function readVariable(key: string) {
        readingVariable = key;
        try {
            const res = await readDeviceVariable(liveDevice.id, key);
            liveVariables = { ...liveVariables, [key]: res.value };
            variableReads = { ...variableReads, [key]: { cached: res.cached, at: new Date().toISOString() } };
        } catch (err) {
            toast.error(`Could not read ${key}`, {
                description: err instanceof Error ? err.message : 'The server did not answer.',
            });
        } finally {
            readingVariable = null;
        }
    }

    function prependEvent(event: DeviceEvent) {
        if (liveEvents.some((e) => e.id === event.id && e.published_at === event.published_at)) {
            return;
        }
        liveEvents = [event, ...liveEvents].slice(0, 200);
    }

    const releaseById = $derived(new Map(liveReleases.map((r) => [r.id, r])));

    const sortedReleases = $derived(
        [...liveReleases].sort((a, b) => {
            const aMatch = a.platform === liveDevice.platform ? 0 : 1;
            const bMatch = b.platform === liveDevice.platform ? 0 : 1;
            return aMatch - bMatch || b.id - a.id;
        }),
    );

    const releaseItems = $derived(
        sortedReleases.map((r) => ({ value: String(r.id), label: `v${r.version} · ${r.platform}` })),
    );

    const chosenRelease = $derived(selectedReleaseId ? releaseById.get(Number(selectedReleaseId)) : undefined);
    const lockedRelease = $derived(
        liveDevice.locked_release_id ? releaseById.get(liveDevice.locked_release_id) : undefined,
    );
    const fleetRelease = $derived(fleet?.firmware_release);
    const latestDeployment = $derived(liveDeployments[0] ?? null);
    const variableEntries = $derived(Object.entries(liveVariables).sort(([a], [b]) => a.localeCompare(b)));
    const metadataEntries = $derived(Object.entries(liveDevice.metadata ?? {}));
    const declaredFunctions = $derived(liveDevice.functions ?? []);

    const asleepUntil = $derived.by(() => {
        if (liveDevice.online || !liveDevice.sleeping_until) {
            return null;
        }
        const until = new Date(liveDevice.sleeping_until);
        return until.getTime() > Date.now() ? until : null;
    });

    function humanize(reason: string): string {
        return reason ? reason.replaceAll('_', ' ').replace(/^./, (c) => c.toUpperCase()) : '—';
    }
    const origin = $derived(typeof window !== 'undefined' ? window.location.origin : 'http://localhost:8000');

    const otaStages: { key: OtaStatus; label: string }[] = [
        { key: 'downloading', label: 'Download' },
        { key: 'flashing', label: 'Flash' },
        { key: 'rebooting', label: 'Reboot' },
        { key: 'succeeded', label: 'Done' },
    ];

    const stageRank: Record<OtaStatus, number> = {
        failed: -1,
        pending: 0,
        deferred: 0,
        downloading: 1,
        staged: 1,
        flashing: 2,
        rebooting: 3,
        succeeded: 4,
    };

    const firmwareSnippet = $derived(firmwareMain({ serverUrl: origin }));

    const appSnippet = $derived.by(() => {
        const fn = declaredFunctions[0] ?? 'ping';
        return `import { Atom } from '@atom/sdk';

// Use an app token (atom tokens create my-app --scope fleet), not the device token.
const atom = new Atom({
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

    function formatDate(iso: string | null): string {
        if (!iso) {
            return 'Never';
        }
        const date = new Date(iso);
        return Number.isNaN(date.getTime())
            ? 'Unknown'
            : date.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
    }

    async function flash(e: SubmitEvent) {
        e.preventDefault();
        const releaseId = Number(selectedReleaseId);
        if (!releaseId) {
            return;
        }

        flashing = true;
        try {
            const res = await triggerDeviceOta(liveDevice.id, releaseId, forceFlash);
            // A device can answer (for example with deferred) before this response arrives; keep its newer status.
            if (res.deployment && !liveDeployments.some((d) => d.id === res.deployment.id)) {
                liveDeployments = [res.deployment, ...liveDeployments].slice(0, 25);
            }
            const release = releaseById.get(releaseId);
            const version = release ? `v${release.version}` : 'the release';
            if (res.dispatched) {
                toast.success(`Sent ${version} to ${liveDevice.name}`);
            } else {
                toast.info(`Queued ${version}`, {
                    description: `${liveDevice.name} is offline. It flashes the next time it connects.`,
                });
            }
        } catch (err) {
            toast.error('Update did not start', {
                description: err instanceof Error ? err.message : 'The server did not accept the request.',
            });
        } finally {
            flashing = false;
        }
    }

    async function decide(approval: 'approved' | 'denied') {
        deciding = true;
        try {
            const res = await setDeviceApproval(liveDevice.id, approval);
            liveDevice = { ...liveDevice, approval: res.device.approval };
            toast.success(approval === 'approved' ? `Approved ${liveDevice.name}` : `Denied ${liveDevice.name}`, {
                description: approval === 'approved' ? 'It connects the next time it tries.' : undefined,
            });
        } catch (err) {
            toast.error(`${liveDevice.name} was not changed`, {
                description: err instanceof Error ? err.message : 'The server refused the change.',
            });
        } finally {
            deciding = false;
        }
    }

    async function setLock(releaseId: number | null) {
        locking = true;
        try {
            const res = releaseId
                ? await lockDeviceFirmware(liveDevice.id, releaseId)
                : await unlockDeviceFirmware(liveDevice.id);
            liveDevice = { ...liveDevice, locked_release_id: res.device.locked_release_id };
            if (res.deployment && !liveDeployments.some((d) => d.id === res.deployment?.id)) {
                liveDeployments = [res.deployment, ...liveDeployments].slice(0, 25);
            }
            const release = releaseId ? releaseById.get(releaseId) : undefined;
            toast.success(release ? `Locked to v${release.version}` : 'Unlocked', {
                description: res.deployment
                    ? `${liveDevice.name} started updating.`
                    : release
                      ? `${liveDevice.name} already runs it.`
                      : 'The device follows its fleet again.',
            });
        } catch (err) {
            toast.error(releaseId ? 'Device was not locked' : 'Device was not unlocked', {
                description: err instanceof Error ? err.message : 'The server refused the request.',
            });
        } finally {
            locking = false;
        }
    }

    async function saveDevice(e: SubmitEvent) {
        e.preventDefault();
        editError = null;

        let metadata: Record<string, unknown> = {};
        if (editMetadataJson.trim()) {
            try {
                const parsed: unknown = JSON.parse(editMetadataJson);
                if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
                    editError = 'Metadata has to be a JSON object, such as {"room": "lab"}.';
                    return;
                }
                metadata = parsed as Record<string, unknown>;
            } catch {
                editError = 'Metadata is not valid JSON. Check for a missing quote or comma.';
                return;
            }
        }

        saving = true;
        try {
            const res = await updateDevice(liveDevice.id, {
                name: editName.trim(),
                fleet: editFleet.trim(),
                platform: editPlatform.trim(),
                firmware_version: editFirmware.trim(),
                tags: editTags
                    .split(',')
                    .map((t) => t.trim())
                    .filter(Boolean),
                metadata,
            });
            liveDevice = { ...liveDevice, ...res.device };
            editing = false;
            toast.success('Device saved');
        } catch (err) {
            editError = err instanceof Error ? err.message : 'The device could not be saved.';
        } finally {
            saving = false;
        }
    }

    async function installNow(dep: OtaDeployment) {
        applyingId = dep.id;
        try {
            const res = await applyOtaDeployment(dep.id);
            if (res.sent) {
                toast.success(`Told ${liveDevice.name} to install now`);
            } else {
                toast.info(`${liveDevice.name} is offline`, {
                    description: 'It installs the staged update under its own policy when it reconnects.',
                });
            }
        } catch (err) {
            toast.error('Install did not start', {
                description: err instanceof Error ? err.message : 'The server did not accept the request.',
            });
        } finally {
            applyingId = null;
        }
    }

    async function removeDevice() {
        const agreed = await confirm({
            title: `Delete ${liveDevice.name}?`,
            description: 'This removes the device from Atom. It cannot be undone.',
            action: 'Delete device',
            destructive: true,
        });
        if (!agreed) {
            return;
        }

        try {
            await deleteDevice(liveDevice.id);
            router.visit('/');
        } catch (err) {
            toast.error('Device was not deleted', {
                description: err instanceof Error ? err.message : 'The server refused the request.',
            });
        }
    }

    async function setVariable(e: SubmitEvent) {
        e.preventDefault();
        const key = varKey.trim();
        if (!key) {
            varError = 'Enter a variable name.';
            return;
        }

        savingVar = true;
        varError = null;
        try {
            const parsed = parseVariableInput(varValue);
            const res = await setDeviceVariable(liveDevice.id, key, parsed);
            liveVariables = { ...liveVariables, [res.key ?? key]: res.value ?? parsed };
            varKey = '';
            varValue = '';
            toast.success(`Set ${key}`);
        } catch (err) {
            varError = err instanceof Error ? err.message : 'The variable could not be set.';
        } finally {
            savingVar = false;
        }
    }

    function editVariable(key: string, value: unknown) {
        varKey = key;
        varValue = typeof value === 'string' ? value : JSON.stringify(value);
    }

    // Returns the error, if any, so a control can show it.
    async function callFunction(name: string, arg: string): Promise<string | undefined> {
        const target = name.trim();
        if (!target) {
            return;
        }

        const startedAt = performance.now();
        const record = {
            id: `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
            name: target,
            arg,
            time: new Date().toLocaleTimeString(),
        };

        try {
            const result = await invokeDeviceFunction(liveDevice.id, target, arg, 10000);
            invocations = [
                {
                    ...record,
                    latencyMs: Math.round(performance.now() - startedAt),
                    value: result.error ? undefined : formatVariableValue(result.return_value),
                    error: result.error,
                },
                ...invocations,
            ].slice(0, 10);
            return result.error;
        } catch (err) {
            const error = err instanceof Error ? err.message : 'The call failed.';
            invocations = [{ ...record, latencyMs: Math.round(performance.now() - startedAt), error }, ...invocations].slice(
                0,
                10,
            );
            return error;
        }
    }
</script>

<svelte:head>
    <title>{liveDevice.name || 'Device'} · Atom</title>
</svelte:head>

<AppShell
    active="devices"
    crumbs={[{ label: 'Devices', href: '/' }, { label: liveDevice.name || 'Device' }]}
    {connectionState}
>
    <PageHeader title={liveDevice.name || 'Device'}>
        {#snippet meta()}
            {#if !liveDevice.online}
                <span id="offline-hint">Signal and commands need the device online.</span>
            {/if}
        {/snippet}
        {#snippet actions()}
            <Toggle
                pressed={signaling}
                onPressedChange={(next, details) => {
                    details.cancel();
                    void toggleSignal(next);
                }}
                disabled={!liveDevice.online || signalPending}
                focusableWhenDisabled
                aria-describedby={liveDevice.online ? undefined : 'offline-hint'}
            >
                <ToggleIcon><RainbowIcon /></ToggleIcon>
                Signal
            </Toggle>
            <!-- Not returning the promise: the menu closes before the confirmation opens. -->
            <Menu onAction={(value) => void runCommand(value as DeviceCommand)}>
                <MenuTrigger
                    disabled={!liveDevice.online}
                    focusableWhenDisabled
                    aria-describedby={liveDevice.online ? undefined : 'offline-hint'}
                >
                    Commands
                    <ChevronDownIcon aria-hidden="true" />
                </MenuTrigger>
                <MenuContent align="end" class="w-56">
                    <MenuItem value="reset">Reset</MenuItem>
                    <MenuItem value="safe_mode">Safe mode…</MenuItem>
                    <MenuItem value="setup">Open setup portal</MenuItem>
                    <MenuSeparator />
                    <MenuItem value="factory_reset" destructive>Factory reset…</MenuItem>
                </MenuContent>
            </Menu>
            <Button onclick={() => (editing = !editing)} aria-pressed={editing}>
                <PencilIcon aria-hidden="true" />
                Edit
            </Button>
            <Button data-variant="destructive" onclick={() => void removeDevice()}>
                <Trash2Icon aria-hidden="true" />
                Delete
            </Button>
        {/snippet}
    </PageHeader>

    {#if liveDevice.approval && liveDevice.approval !== 'approved'}
        <section
            class="panel mb-6 flex flex-wrap items-center justify-between gap-4 border-warn/50 p-4"
            aria-label="Approval"
        >
            <div class="min-w-0">
                <p class="font-medium">
                    {liveDevice.approval === 'denied' ? 'Denied' : 'Waiting in quarantine'}
                </p>
                <p class="mt-0.5 text-sm text-fg-muted">
                    {liveDevice.approval === 'denied'
                        ? 'This device can’t connect or register itself again until you approve it.'
                        : `This device registered itself with ${liveDevice.fleet}'s provisioning key. It can't connect until you approve it.`}
                    {#if liveDevice.hardware_id}
                        Hardware ID <span class="font-mono text-xs text-fg">{liveDevice.hardware_id}</span>.
                    {/if}
                </p>
            </div>
            <div class="flex gap-2">
                <Button data-variant="solid" disabled={deciding} onclick={() => void decide('approved')}>Approve</Button>
                {#if liveDevice.approval !== 'denied'}
                    <Button disabled={deciding} onclick={() => void decide('denied')}>Deny</Button>
                {/if}
            </div>
        </section>
    {/if}

    {#if editing}
        <form onsubmit={saveDevice} class="panel mb-6 flex flex-col gap-4 p-4">
            <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                <Field>
                    <FieldLabel>Name</FieldLabel>
                    <Input bind:value={editName} required />
                </Field>
                <Field>
                    <FieldLabel>Fleet</FieldLabel>
                    <Input bind:value={editFleet} class="font-mono" />
                </Field>
                <Field>
                    <FieldLabel>Platform</FieldLabel>
                    <Input bind:value={editPlatform} class="font-mono" />
                </Field>
                <Field>
                    <FieldLabel>Firmware version</FieldLabel>
                    <Input bind:value={editFirmware} class="font-mono" />
                </Field>
            </div>
            <Field>
                <FieldLabel>Tags</FieldLabel>
                <Input bind:value={editTags} placeholder="canary, desk" class="font-mono" />
                <FieldDescription>Comma separated. Rollout waves pick devices by tag.</FieldDescription>
            </Field>
            <Field>
                <FieldLabel>Metadata</FieldLabel>
                <Textarea bind:value={editMetadataJson} rows={4} class="font-mono text-xs" spellcheck={false} />
                <FieldDescription>A JSON object of your own labels, such as location or hardware revision.</FieldDescription>
            </Field>
            {#if editError}
                <p role="alert" class="text-xs text-danger">{editError}</p>
            {/if}
            <div class="flex justify-end gap-2">
                <Button onclick={() => (editing = false)}>Cancel</Button>
                <Button type="submit" data-variant="solid" disabled={saving} focusableWhenDisabled>
                    {saving ? 'Saving…' : 'Save changes'}
                </Button>
            </div>
        </form>
    {:else}
        <div class="panel mb-6 grid gap-x-10 gap-y-6 p-4 sm:grid-cols-2 xl:grid-cols-3">
            <section aria-labelledby="general-heading">
                <h2 id="general-heading" class="panel-title mb-3">General</h2>
                <dl class="grid grid-cols-[6.5rem_minmax(0,1fr)] items-center gap-y-2">
                    <dt class="text-fg-muted">ID</dt>
                    <dd class="flex min-w-0 items-center gap-1">
                        <span class="truncate font-mono text-xs">{liveDevice.uid}</span>
                        <CopyButton text={liveDevice.uid ?? ''} label="Copy device ID" />
                    </dd>
                    <dt class="text-fg-muted">Fleet</dt>
                    <dd class="truncate">
                        <a href={fleetHref(liveDevice.fleet || 'default')} use:inertia class="underline-offset-4 hover:underline">
                            {liveDevice.fleet || 'default'}
                        </a>
                        {#if liveDevice.development}
                            <span class="ms-2 text-xs text-fg-muted">Development device</span>
                        {/if}
                    </dd>
                    <dt class="text-fg-muted">Platform</dt>
                    <dd class="truncate">{liveDevice.platform || 'unknown'}</dd>
                    <dt class="text-fg-muted">Tags</dt>
                    <dd class="flex min-w-0 flex-wrap gap-1">
                        {#each liveDevice.tags ?? [] as tag (tag)}
                            <span class="rounded-sm border border-line-strong px-1.5 font-mono text-xs leading-5">{tag}</span>
                        {:else}
                            <span class="text-fg-subtle">None</span>
                        {/each}
                    </dd>
                    <dt class="text-fg-muted">Registered</dt>
                    <dd class="truncate">{formatDate(liveDevice.created_at)}</dd>
                </dl>
            </section>

            <section aria-labelledby="state-heading">
                <h2 id="state-heading" class="panel-title mb-3">State</h2>
                <dl class="grid grid-cols-[6.5rem_minmax(0,1fr)] items-center gap-y-2">
                    <dt class="text-fg-muted">Status</dt>
                    <dd class="flex flex-wrap items-center gap-2">
                        <Status tone={liveDevice.online ? 'live' : 'idle'} pulse>
                            {liveDevice.online ? 'Online' : asleepUntil ? 'Asleep' : 'Offline'}
                        </Status>
                        {#if liveDevice.safe_mode}
                            <span class="rounded-sm border border-warn/50 px-1.5 text-xs leading-5 text-warn">
                                Safe mode
                            </span>
                        {/if}
                    </dd>
                    {#if asleepUntil}
                        <dt class="text-fg-muted">Asleep until</dt>
                        <dd class="truncate font-mono text-xs leading-5" title={asleepUntil.toLocaleString()}>
                            {asleepUntil.toDateString() === new Date().toDateString()
                                ? asleepUntil.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
                                : asleepUntil.toLocaleString(undefined, {
                                      month: 'short',
                                      day: 'numeric',
                                      hour: '2-digit',
                                      minute: '2-digit',
                                  })}
                        </dd>
                    {/if}
                    <dt class="text-fg-muted">Last seen</dt>
                    <dd class="truncate" title={formatDate(liveDevice.last_seen_at)}>
                        {liveDevice.online ? 'Connected now' : formatRelativeTime(liveDevice.last_seen_at)}
                    </dd>
                    <dt class="text-fg-muted">Firmware</dt>
                    <dd class="font-mono text-xs">v{liveDevice.firmware_version || '0.0.0'}</dd>
                    <dt class="text-fg-muted">Last reset</dt>
                    <dd class="truncate">{humanize(liveDevice.last_reset_reason)}</dd>
                    {#if liveDevice.last_disconnect_reason}
                        <dt class="text-fg-muted">Disconnect</dt>
                        <dd class="truncate">{humanize(liveDevice.last_disconnect_reason)}</dd>
                    {/if}
                    {#if shownCommand}
                        <dt class="text-fg-muted">Command</dt>
                        <dd class="min-w-0">
                            <Status tone={commandTones[shownCommand.status]}>
                                {commandNames[shownCommand.command]} {commandStatusLabels[shownCommand.status]}
                            </Status>
                            {#if shownCommand.error}
                                <p class="mt-0.5 text-xs text-pretty text-fg-muted">{sentence(shownCommand.error)}</p>
                            {/if}
                        </dd>
                    {/if}
                    {#if latestDeployment && latestDeployment.status !== 'succeeded'}
                        <dt class="text-fg-muted">Update</dt>
                        <dd>
                            <Status tone={otaTone(latestDeployment.status)}>
                                {otaLabel(latestDeployment.status)}
                                {#if isOtaActive(latestDeployment.status) && latestDeployment.status !== 'pending'}
                                    {Math.round(latestDeployment.progress)}%
                                {/if}
                            </Status>
                        </dd>
                    {/if}
                </dl>
            </section>

            <section aria-labelledby="metadata-heading">
                <h2 id="metadata-heading" class="panel-title mb-3">Metadata</h2>
                {#if metadataEntries.length === 0}
                    <p class="text-fg-muted">
                        No labels yet. Use Edit to record things like location or hardware revision.
                    </p>
                {:else}
                    <dl class="grid grid-cols-[6.5rem_minmax(0,1fr)] gap-y-2">
                        {#each metadataEntries as [key, value] (key)}
                            <dt class="truncate text-fg-muted">{key}</dt>
                            <dd class="truncate font-mono text-xs leading-5">{formatVariableValue(value)}</dd>
                        {/each}
                    </dl>
                {/if}
            </section>
        </div>
    {/if}

    <VitalsPanel
        {vitals}
        loading={vitalsLoading}
        refreshing={vitalsRefreshing}
        online={liveDevice.online}
        onRefresh={() => void refreshVitals()}
    />

    <div class="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_23rem]">
        <Tabs defaultValue="events" class="min-w-0">
            <TabsList aria-label="Device views">
                <TabsTab value="events">Events</TabsTab>
                {#if screens.length > 0}
                    <TabsTab value="screen">{screens.length > 1 ? 'Screens' : 'Screen'}</TabsTab>
                {/if}
                <TabsTab value="telemetry">Telemetry</TabsTab>
                <TabsTab value="firmware">Firmware</TabsTab>
                <TabsTab value="connect">Connect</TabsTab>
            </TabsList>

            <TabsPanel value="events" class="pt-4">
                <EventStream
                    events={liveEvents}
                    prefix={prefixFilter}
                    paused={streamPaused}
                    showDevice={false}
                    defaultFleet={liveDevice.fleet || 'default'}
                    listClass="h-[26rem]"
                    onPrefixChange={(value) => (prefixFilter = value)}
                    onTogglePause={() => (streamPaused = !streamPaused)}
                    onClear={() => (liveEvents = [])}
                    onPublished={prependEvent}
                />
            </TabsPanel>

            {#if screens.length > 0}
                <TabsPanel value="screen" class="flex flex-col gap-4 pt-4">
                    {#each screens as screen (screen.display)}
                        <DeviceScreenPanel
                            deviceId={liveDevice.id}
                            {screen}
                            variables={liveVariables}
                            online={liveDevice.online}
                            onSaved={applyScreen}
                        />
                    {/each}
                </TabsPanel>
            {/if}

            <TabsPanel value="telemetry" class="pt-4">
                <DeviceTelemetry deviceId={liveDevice.id} />
            </TabsPanel>

            <TabsPanel value="firmware" class="pt-4">
                {#if liveReleases.length === 0}
                    <div class="panel px-6 py-12 text-center">
                        <p class="text-base font-medium">No firmware to flash</p>
                        <p class="mt-1 text-fg-muted">
                            Upload a release from
                            <a href="/#firmware" class="text-fg underline underline-offset-4">Firmware</a>, then come back
                            to send it to this device.
                        </p>
                    </div>
                {:else}
                    <form onsubmit={flash} class="flex flex-wrap items-end gap-3">
                        <Field class="min-w-0 flex-1 basis-64">
                            <FieldLabel>Release</FieldLabel>
                            <Select bind:value={selectedReleaseId} items={releaseItems}>
                                <SelectTrigger class="justify-between font-mono">
                                    <SelectValue class="truncate" />
                                </SelectTrigger>
                                <SelectContent>
                                    {#each sortedReleases as release (release.id)}
                                        <SelectItem value={String(release.id)}>
                                            <span class="font-mono">v{release.version}</span>
                                            <span class="text-fg-muted">
                                                {release.platform} · {formatBytes(release.size_bytes)}
                                            </span>
                                        </SelectItem>
                                    {/each}
                                </SelectContent>
                            </Select>
                        </Field>
                        <Button
                            type="submit"
                            data-variant="solid"
                            disabled={flashing || !selectedReleaseId}
                            focusableWhenDisabled
                        >
                            {flashing ? 'Sending…' : 'Flash device'}
                        </Button>
                        <Button
                            disabled={locking || !selectedReleaseId || liveDevice.locked_release_id === Number(selectedReleaseId)}
                            focusableWhenDisabled
                            onclick={() => void setLock(Number(selectedReleaseId))}
                        >
                            Lock to this release
                        </Button>
                        <label class="basis-full items-start">
                            <Checkbox bind:checked={forceFlash} class="mt-0.5"><CheckboxIndicator /></Checkbox>
                            <span>
                                Force
                                <span class="block text-xs text-fg-muted">
                                    Install even if the device has updates disabled
                                </span>
                            </span>
                        </label>
                    </form>

                    <div class="mt-3 flex flex-wrap items-center gap-x-3 gap-y-2 text-sm text-fg-muted">
                        {#if liveDevice.locked_release_id}
                            <span>
                                Locked to
                                <span class="font-mono text-fg">v{lockedRelease?.version ?? '?'}</span>. It installs this
                                release and stays on it, whatever its fleet releases.
                            </span>
                            <Button data-size="sm" disabled={locking} focusableWhenDisabled onclick={() => void setLock(null)}>
                                Unlock
                            </Button>
                        {:else if liveDevice.development}
                            <span>A development device keeps whatever firmware you flash to it.</span>
                        {:else if fleetRelease}
                            <span>
                                Follows <span class="font-mono text-fg">v{fleetRelease.version}</span>, the firmware
                                released to {liveDevice.fleet}. A build flashed here is replaced when the device reconnects,
                                unless you lock it.
                            </span>
                        {/if}
                    </div>

                    {#if chosenRelease}
                        <p class="mt-2 text-xs text-fg-muted">
                            <span class="font-mono">{chosenRelease.filename}</span> · SHA-256
                            <span class="font-mono">{shortSha(chosenRelease.sha256)}</span>
                            {#if chosenRelease.platform !== liveDevice.platform}
                                <span class="text-warn">
                                    · built for {chosenRelease.platform}, this device is {liveDevice.platform}
                                </span>
                            {/if}
                        </p>
                    {/if}

                    {#if latestDeployment}
                        {@const release = releaseById.get(latestDeployment.release_id)}
                        {@const rank = stageRank[latestDeployment.status]}
                        {@const failed = latestDeployment.status === 'failed'}
                        <div class="panel mt-5 p-4">
                            <div class="flex items-center justify-between gap-3">
                                <p class="font-medium">
                                    {release ? `Update to v${release.version}` : 'Latest update'}
                                </p>
                                <Status tone={otaTone(latestDeployment.status)}>
                                    {otaLabel(latestDeployment.status)}
                                </Status>
                            </div>
                            <Progress
                                value={latestDeployment.status === 'succeeded' ? 100 : latestDeployment.progress}
                                aria-label="Update progress"
                                class="mt-4"
                            >
                                <ProgressTrack>
                                    <ProgressIndicator class={failed ? '!bg-danger' : ''} />
                                </ProgressTrack>
                            </Progress>
                            <ol class="mt-3 grid grid-cols-4 text-xs">
                                {#each otaStages as stage, index (stage.key)}
                                    <li
                                        aria-current={latestDeployment.status === stage.key ? 'step' : undefined}
                                        class={[
                                            index > 0 && 'text-center last:text-end',
                                            failed || rank < index + 1 ? 'text-fg-subtle' : 'text-fg',
                                            latestDeployment.status === stage.key && 'font-medium',
                                        ]}
                                    >
                                        {stage.label}
                                    </li>
                                {/each}
                            </ol>
                            {#if failed && latestDeployment.error_message}
                                <p class="mt-3 text-xs text-danger">{latestDeployment.error_message}</p>
                            {:else if latestDeployment.status === 'staged'}
                                <div class="mt-3 flex flex-wrap items-center justify-between gap-3">
                                    <p class="text-xs text-fg-muted">
                                        Downloaded and verified.
                                        {latestDeployment.error_message || 'The device installs it under its own update policy.'}
                                    </p>
                                    <Button
                                        data-size="sm"
                                        disabled={applyingId === latestDeployment.id}
                                        focusableWhenDisabled
                                        onclick={() => void installNow(latestDeployment)}
                                    >
                                        Install now
                                    </Button>
                                </div>
                            {/if}
                        </div>
                    {/if}

                    {#if liveDeployments.length > 0}
                        <h3 class="mt-8 mb-3 font-medium">History</h3>
                        <div class="scroll-thin overflow-x-auto">
                            <table class="data-table">
                                <thead>
                                    <tr>
                                        <th>Release</th>
                                        <th>Status</th>
                                        <th>Detail</th>
                                        <th>Updated</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {#each liveDeployments.slice(0, 8) as dep (dep.id)}
                                        {@const release = releaseById.get(dep.release_id)}
                                        <tr>
                                            <td>
                                                {#if release}
                                                    <span class="font-mono text-xs">v{release.version}</span>
                                                    <span class="ms-2 text-fg-muted">{release.platform}</span>
                                                {:else}
                                                    <span class="text-fg-muted">Deleted release</span>
                                                {/if}
                                            </td>
                                            <td><Status tone={otaTone(dep.status)}>{otaLabel(dep.status)}</Status></td>
                                            <td class="max-w-64 truncate text-xs text-fg-muted" title={dep.error_message}>
                                                {#if dep.status === 'failed' && dep.error_message}
                                                    <span class="text-danger">{dep.error_message}</span>
                                                {:else if dep.status === 'staged'}
                                                    <span class="inline-flex items-center gap-2">
                                                        <span class="truncate">{dep.error_message || 'Waiting for the device'}</span>
                                                        <Button
                                                            data-size="sm"
                                                            disabled={applyingId === dep.id}
                                                            focusableWhenDisabled
                                                            onclick={() => void installNow(dep)}
                                                        >
                                                            Install now
                                                        </Button>
                                                    </span>
                                                {:else if dep.status === 'pending'}
                                                    Waiting for the device
                                                {:else if dep.status === 'deferred'}
                                                    Waiting for the device to enable updates
                                                {:else if isOtaActive(dep.status)}
                                                    {Math.round(dep.progress)}%
                                                {:else}
                                                    —
                                                {/if}
                                            </td>
                                            <td class="text-fg-muted">
                                                {formatRelativeTime(dep.completed_at ?? dep.updated_at)}
                                            </td>
                                        </tr>
                                    {/each}
                                </tbody>
                            </table>
                        </div>
                    {/if}
                {/if}
            </TabsPanel>

            <TabsPanel value="connect" class="pt-4">
                <section aria-labelledby="firmware-snippet-heading">
                    <h3 id="firmware-snippet-heading" class="panel-title">On the device</h3>
                    <p class="mt-1 mb-3 max-w-2xl text-fg-muted">
                        The smallest PlatformIO sketch for {liveDevice.name}. Give it its token over USB with
                        <code class="font-mono">atom serial provision --token &lt;token&gt;</code>, and Wi-Fi through
                        the Atom-Setup network it opens on first boot.
                    </p>
                    <CodeBlock code={firmwareSnippet} class="max-h-96" />
                </section>
                <section aria-labelledby="app-snippet-heading" class="mt-8">
                    <h3 id="app-snippet-heading" class="panel-title">From your app</h3>
                    <p class="mt-1 mb-3 max-w-2xl text-fg-muted">
                        The TypeScript SDK in your own app or website reads and controls this device with an API token
                        from Team settings.
                    </p>
                    <CodeBlock code={appSnippet} />
                </section>
            </TabsPanel>
        </Tabs>

        <div class="flex min-w-0 flex-col gap-6">
            {#if liveDevice.components?.length}
                <DeviceControls
                    components={liveDevice.components}
                    variables={liveVariables}
                    online={liveDevice.online}
                    onCall={callFunction}
                />
            {/if}
            <DeviceInfo
                deviceId={liveDevice.id}
                deviceName={liveDevice.name}
                info={liveDevice.info ?? {}}
                updatedAt={liveDevice.info_updated_at}
                online={liveDevice.online}
            />

            <section aria-labelledby="variables-heading" class="panel">
                <h2 id="variables-heading" class="panel-title border-b border-line px-4 py-3">Variables</h2>
                {#if variableEntries.length === 0}
                    <p class="px-4 py-5 text-fg-muted">This device has not reported any variables.</p>
                {:else}
                    <div class="scroll-thin overflow-x-auto">
                        <table class="data-table table-fixed">
                            <thead>
                                <tr>
                                    <th class="w-[34%]">Name</th>
                                    <th class="w-16">Type</th>
                                    <th>Value</th>
                                    <th class="w-10"><span class="sr-only">Read live</span></th>
                                </tr>
                            </thead>
                            <tbody>
                                {#each variableEntries as [key, value] (key)}
                                    {@const read = variableReads[key]}
                                    <tr>
                                        <td class="truncate">
                                            <button
                                                type="button"
                                                class="max-w-full cursor-pointer truncate font-mono text-xs text-fg underline-offset-4 hover:underline"
                                                title="Edit this variable"
                                                onclick={() => editVariable(key, value)}
                                            >
                                                {key}
                                            </button>
                                        </td>
                                        <td class="font-mono text-xs text-fg-subtle">
                                            {liveDevice.variable_types?.[key] ?? '—'}
                                        </td>
                                        <td class="font-mono text-xs text-fg-muted">
                                            <div class="flex min-w-0 items-baseline gap-1.5">
                                                <span class="truncate" title={formatVariableValue(value)}>
                                                    {formatVariableValue(value)}
                                                </span>
                                                {#if read}
                                                    <span
                                                        class={['shrink-0 font-sans', read.cached ? 'text-warn' : 'text-fg-subtle']}
                                                        title={read.cached
                                                            ? 'The device did not answer, so this is the last value it reported'
                                                            : `Read from the device at ${new Date(read.at).toLocaleTimeString()}`}
                                                    >
                                                        {read.cached ? 'cached' : 'live'}
                                                    </span>
                                                {/if}
                                            </div>
                                        </td>
                                        <td class="px-1!">
                                            <Button
                                                data-variant="ghost"
                                                data-size="sm"
                                                aria-label={`Read ${key} from the device`}
                                                title={`Read ${key} from the device`}
                                                disabled={readingVariable !== null}
                                                focusableWhenDisabled
                                                onclick={() => void readVariable(key)}
                                            >
                                                <RefreshCwIcon aria-hidden="true" class={readingVariable === key ? 'animate-spin' : ''} />
                                            </Button>
                                        </td>
                                    </tr>
                                {/each}
                            </tbody>
                        </table>
                    </div>
                {/if}
                <form onsubmit={setVariable} class="flex flex-col gap-2 p-4">
                    <div class="flex gap-2">
                        <Input bind:value={varKey} aria-label="Variable name" placeholder="name" class="min-w-0 flex-1 font-mono" />
                        <Input bind:value={varValue} aria-label="Variable value" placeholder="value" class="min-w-0 flex-1 font-mono" />
                        <Button type="submit" disabled={savingVar} focusableWhenDisabled>Set</Button>
                    </div>
                    {#if varError}
                        <p role="alert" class="text-xs text-danger">{varError}</p>
                    {:else}
                        <p class="text-xs text-fg-subtle">Numbers, true, false, null and JSON are stored as typed values.</p>
                    {/if}
                </form>
            </section>

            <section aria-labelledby="functions-heading" class="panel">
                <h2 id="functions-heading" class="panel-title border-b border-line px-4 py-3">Functions</h2>
                <ul>
                    {#each declaredFunctions as fn (fn)}
                        <li class="flex items-center gap-2 border-b border-line px-4 py-2">
                            <span class="w-28 shrink-0 truncate font-mono text-xs" title={fn}>{fn}</span>
                            <Input
                                bind:value={fnArgs[fn]}
                                aria-label={`Argument for ${fn}`}
                                placeholder="argument"
                                class="min-w-0 flex-1 font-mono"
                            />
                            <Button aria-label={`Call ${fn}`} onclick={() => callFunction(fn, fnArgs[fn] ?? '')}>
                                Call
                            </Button>
                        </li>
                    {/each}
                    <li class="flex items-center gap-2 px-4 py-2">
                        <Input
                            bind:value={customFn}
                            aria-label="Function name"
                            placeholder={declaredFunctions.length ? 'other function' : 'function name'}
                            class="w-28 shrink-0 font-mono"
                        />
                        <Input
                            bind:value={customArg}
                            aria-label="Argument"
                            placeholder="argument"
                            class="min-w-0 flex-1 font-mono"
                        />
                        <Button disabled={!customFn.trim()} onclick={() => callFunction(customFn, customArg)}>Call</Button>
                    </li>
                </ul>
                {#if declaredFunctions.length === 0}
                    <p class="border-t border-line px-4 py-3 text-xs text-fg-subtle">
                        This device has not declared any functions. You can still call one by name.
                    </p>
                {/if}
                {#if invocations.length > 0}
                    <ul aria-label="Recent calls" class="border-t border-line">
                        {#each invocations as call (call.id)}
                            <li class="border-b border-line px-4 py-2 last:border-b-0">
                                <div class="flex items-baseline justify-between gap-3">
                                    <span class="truncate font-mono text-xs">
                                        {call.name}({call.arg ? JSON.stringify(call.arg) : ''})
                                    </span>
                                    <span class="shrink-0 text-xs text-fg-subtle tabular-nums">
                                        {call.latencyMs} ms · {call.time}
                                    </span>
                                </div>
                                {#if call.error}
                                    <p class="mt-1 text-xs text-danger">{call.error}</p>
                                {:else}
                                    <pre class="mt-1 overflow-x-auto text-xs text-fg-muted">{call.value}</pre>
                                {/if}
                            </li>
                        {/each}
                    </ul>
                {/if}
            </section>
        </div>
    </div>
</AppShell>

<ConfirmDialog {confirm} />
