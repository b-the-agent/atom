<script lang="ts">
    import { inertia, router } from '@inertiajs/svelte';
    import EllipsisIcon from '@lucide/svelte/icons/ellipsis';
    import PlusIcon from '@lucide/svelte/icons/plus';
    import SettingsIcon from '@lucide/svelte/icons/settings';
    import UploadIcon from '@lucide/svelte/icons/upload';
    import { createConfirm } from '@ui-sdk/svelte/alert-dialog';
    import { Button } from '@ui-sdk/svelte/button';
    import { Menu, MenuContent, MenuItem, MenuTrigger } from '@ui-sdk/svelte/menu';
    import { Progress, ProgressIndicator, ProgressTrack } from '@ui-sdk/svelte/progress';
    import { Switch, SwitchThumb } from '@ui-sdk/svelte/switch';
    import { toast } from '@ui-sdk/svelte/toast';
    import AddFleetDevicesDialog from '@/components/AddFleetDevicesDialog.svelte';
    import ConfirmDialog, { type ConfirmRequest } from '@/components/ConfirmDialog.svelte';
    import FleetDialog from '@/components/FleetDialog.svelte';
    import PageHeader from '@/components/PageHeader.svelte';
    import Status, { type Tone } from '@/components/Status.svelte';
    import UploadReleaseDialog from '@/components/UploadReleaseDialog.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import {
        deleteFleet,
        releaseFleetFirmware,
        setDeviceApproval,
        unreleaseFleetFirmware,
        updateDevice,
    } from '@/lib/api';
    import { fleetHref } from '@/lib/fleets';
    import { formatBytes, formatRelativeTime } from '@/lib/format';
    import { applyOtaFrame, isOtaActive, otaLabel } from '@/lib/ota';
    import { TelemetrySocket } from '@/lib/ws';
    import type {
        ConnectionState,
        Device,
        FirmwareRelease,
        Fleet,
        FleetShowProps,
        OtaDeployment,
    } from '@/types/atom';

    let {
        fleet,
        devices = [],
        otherDevices = [],
        releases = [],
        deployments = [],
        rollout = null,
    }: FleetShowProps = $props();

    let liveDevices = $state<Device[]>([]);
    let liveDeployments = $state<OtaDeployment[]>([]);
    let connectionState = $state<ConnectionState>('disconnected');
    let settingsOpen = $state(false);
    let addOpen = $state(false);
    let uploadOpen = $state(false);
    let releasingId = $state<number | null>(null);

    const confirm = createConfirm<ConfirmRequest>();

    $effect(() => {
        liveDevices = devices.map((d) => ({ ...d }));
    });

    $effect(() => {
        liveDeployments = deployments.map((d) => ({ ...d }));
    });

    $effect(() => {
        const ws = new TelemetrySocket({
            fleet: fleet.name,
            onStateChange: (state) => (connectionState = state),
            onPresence: (frame) => {
                liveDevices = liveDevices.map((d) =>
                    d.id === frame.device_id ? { ...d, online: frame.online, last_seen_at: new Date().toISOString() } : d,
                );
            },
            onOtaStatus: (frame) => {
                if (!liveDevices.some((d) => d.id === frame.device_id)) {
                    return;
                }
                liveDeployments = applyOtaFrame(liveDeployments, frame, 50);
                const release = releases.find((r) => r.id === frame.release_id);
                if (frame.status === 'succeeded' && release) {
                    liveDevices = liveDevices.map((d) =>
                        d.id === frame.device_id ? { ...d, firmware_version: release.version } : d,
                    );
                }
            },
        });
        ws.connect();
        return () => ws.close();
    });

    const released = $derived(fleet.firmware_release ?? null);
    const memberDevices = $derived(liveDevices.filter((d) => d.approval === 'approved'));
    const waitingDevices = $derived(liveDevices.filter((d) => d.approval !== 'approved'));
    const onlineCount = $derived(memberDevices.filter((d) => d.online).length);
    const targets = $derived(memberDevices.filter((d) => !d.development && !d.locked_release_id));
    const upToDate = $derived(released ? targets.filter((d) => d.firmware_version === released.version).length : 0);

    const latestDeploymentByDevice = $derived.by(() => {
        const map = new Map<number, OtaDeployment>();
        for (const dep of liveDeployments) {
            if (!map.has(dep.device_id)) {
                map.set(dep.device_id, dep);
            }
        }
        return map;
    });

    const updatingCount = $derived(
        targets.filter((d) => {
            const dep = latestDeploymentByDevice.get(d.id);
            return dep !== undefined && isOtaActive(dep.status);
        }).length,
    );

    type FirmwareState = { tone: Tone | null; label: string };

    function firmwareState(device: Device): FirmwareState {
        const dep = latestDeploymentByDevice.get(device.id);
        if (dep && isOtaActive(dep.status)) {
            return {
                tone: 'busy',
                label: dep.status === 'pending' ? 'Update pending' : `${otaLabel(dep.status)} ${Math.round(dep.progress)}%`,
            };
        }
        if (dep?.status === 'deferred') {
            return { tone: 'warn', label: 'Update deferred' };
        }
        if (device.locked_release_id) {
            const locked = releases.find((r) => r.id === device.locked_release_id);
            return { tone: null, label: locked ? `Locked to v${locked.version}` : 'Locked' };
        }
        if (device.development) {
            return { tone: null, label: 'Development device' };
        }
        if (!released) {
            return { tone: null, label: '' };
        }
        if (device.firmware_version === released.version) {
            return { tone: null, label: 'On release' };
        }
        if (dep?.status === 'failed' && dep.release_id === released.id) {
            return { tone: 'danger', label: 'Update failed' };
        }
        return { tone: 'warn', label: 'Behind release' };
    }

    function plural(count: number, noun: string): string {
        return `${count.toLocaleString()} ${noun}${count === 1 ? '' : 's'}`;
    }

    function mergeDeployments(incoming: OtaDeployment[]) {
        const ids = new Set(incoming.map((d) => d.id));
        liveDeployments = [...incoming, ...liveDeployments.filter((d) => !ids.has(d.id))].slice(0, 50);
    }

    function failure(err: unknown, fallback: string): string {
        return err instanceof Error ? err.message : fallback;
    }

    async function release(rel: FirmwareRelease) {
        const agreed = await confirm({
            title: `Release v${rel.version} to ${fleet.name}?`,
            description:
                'Every device in the fleet except development devices installs this build now, or when it next connects. Devices that join the fleet later get it too.',
            action: 'Release firmware',
        });
        if (!agreed) {
            return;
        }

        releasingId = rel.id;
        try {
            const res = await releaseFleetFirmware(fleet.name, rel.id);
            mergeDeployments(res.deployments);
            toast.success(`Released v${rel.version}`, {
                description: res.deployments.length
                    ? `${plural(res.deployments.length, 'device')} started updating.`
                    : 'Every device is already on it or is a development device.',
            });
            router.reload({ only: ['fleet', 'deployments'] });
        } catch (err) {
            toast.error('Firmware was not released', { description: failure(err, 'The server refused the release.') });
        } finally {
            releasingId = null;
        }
    }

    async function unrelease() {
        const agreed = await confirm({
            title: 'Stop releasing firmware?',
            description:
                'Devices keep the firmware they run, and updates already queued still install. New devices stay on whatever they were flashed with.',
            action: 'Stop releasing',
        });
        if (!agreed) {
            return;
        }
        try {
            await unreleaseFleetFirmware(fleet.name);
            router.reload({ only: ['fleet'] });
        } catch (err) {
            toast.error('Release was not stopped', { description: failure(err, 'The server refused the request.') });
        }
    }

    async function setDevelopment(device: Device, development: boolean) {
        liveDevices = liveDevices.map((d) => (d.id === device.id ? { ...d, development } : d));
        try {
            await updateDevice(device.id, { development });
            router.reload({ only: ['fleet', 'devices', 'deployments'] });
        } catch (err) {
            liveDevices = liveDevices.map((d) => (d.id === device.id ? { ...d, development: !development } : d));
            toast.error(`${device.name} was not changed`, { description: failure(err, 'The server refused the change.') });
        }
    }

    async function decide(device: Device, approval: 'approved' | 'denied') {
        if (approval === 'denied') {
            const agreed = await confirm({
                title: `Deny ${device.name}?`,
                description:
                    'It can’t connect, and its provisioning key can’t register it again. Approve it later to let it in, or delete it.',
                action: 'Deny device',
                destructive: true,
            });
            if (!agreed) {
                return;
            }
        }
        try {
            const res = await setDeviceApproval(device.id, approval);
            liveDevices = liveDevices.map((d) => (d.id === device.id ? { ...d, approval: res.device.approval } : d));
            toast.success(approval === 'approved' ? `Approved ${device.name}` : `Denied ${device.name}`, {
                description: approval === 'approved' ? 'It connects the next time it tries.' : undefined,
            });
            router.reload({ only: ['fleet', 'devices'] });
        } catch (err) {
            toast.error(`${device.name} was not changed`, { description: failure(err, 'The server refused the change.') });
        }
    }

    async function removeFleet() {
        const agreed = await confirm({
            title: `Delete ${fleet.name}?`,
            description: `Its ${plural(releases.length, 'release')} move to the default fleet. A fleet with devices can't be deleted.`,
            action: 'Delete fleet',
            destructive: true,
        });
        if (!agreed) {
            return;
        }
        try {
            await deleteFleet(fleet.name);
            toast.success(`Deleted ${fleet.name}`);
            router.visit('/fleets');
        } catch (err) {
            toast.error('Fleet was not deleted', { description: failure(err, 'The server refused the request.') });
        }
    }

    function handleSaved(saved: Fleet) {
        if (saved.name !== fleet.name) {
            router.visit(fleetHref(saved.name), { replace: true });
        } else {
            router.reload({ only: ['fleet'] });
        }
    }

    function handleAdded(count: number, incoming: OtaDeployment[]) {
        toast.success(`Added ${plural(count, 'device')}`, {
            description: incoming.length ? `${plural(incoming.length, 'device')} started updating.` : undefined,
        });
        router.reload();
    }

    function handleUploaded(rel: FirmwareRelease) {
        toast.success(`Uploaded v${rel.version}`);
        router.reload({ only: ['releases'] });
    }
</script>

<svelte:head>
    <title>{fleet.name} · Fleets · Atom</title>
</svelte:head>

<AppShell active="fleets" crumbs={[{ label: 'Fleets', href: '/fleets' }, { label: fleet.name }]} {connectionState}>
    <PageHeader title={fleet.name}>
        {#snippet meta()}
            {#if fleet.description}{fleet.description} ·{/if}
            {plural(memberDevices.length, 'device')} · {onlineCount} online
            {#if fleet.platform}
                · <span class="font-mono text-xs">{fleet.platform}</span>
            {/if}
        {/snippet}
        {#snippet actions()}
            <Button onclick={() => (settingsOpen = true)}>
                <SettingsIcon aria-hidden="true" />
                Settings
            </Button>
            <Button data-variant="solid" onclick={() => (addOpen = true)}>
                <PlusIcon aria-hidden="true" />
                Add devices
            </Button>
            <Menu>
                <MenuTrigger aria-label="More fleet actions" data-variant="ghost">
                    <EllipsisIcon aria-hidden="true" />
                </MenuTrigger>
                <MenuContent align="end">
                    <MenuItem class="text-danger" onSelect={() => void removeFleet()}>Delete fleet</MenuItem>
                </MenuContent>
            </Menu>
        {/snippet}
    </PageHeader>

    <section class="panel mb-8 p-4" aria-labelledby="released-firmware">
        <div class="flex flex-wrap items-start justify-between gap-4">
            <div class="min-w-0">
                <h2 id="released-firmware" class="text-sm font-medium text-fg-muted">Released firmware</h2>
                {#if released}
                    <p class="mt-1 flex flex-wrap items-baseline gap-x-3">
                        <span class="font-mono text-lg font-medium">v{released.version}</span>
                        <span class="text-fg-muted">
                            {released.platform} · uploaded {formatRelativeTime(released.created_at)}
                        </span>
                    </p>
                {:else}
                    <p class="mt-1 max-w-xl text-fg-muted">
                        Nothing is released. Release a build below and every device in this fleet runs it, except
                        development devices.
                    </p>
                {/if}
            </div>
            {#if released}
                <Button onclick={() => void unrelease()}>Stop releasing</Button>
            {/if}
        </div>

        {#if rollout}
            <p class="mt-3 text-sm text-fg-muted">
                <a href={`/rollouts/${rollout.id}`} use:inertia class="text-fg underline underline-offset-4">
                    A rollout of v{rollout.release_version}
                </a>
                is {rollout.status}. It decides what this fleet runs until it finishes, then its release becomes the
                fleet's.
            </p>
        {/if}

        {#if released && targets.length > 0}
            <div class="mt-4 flex flex-wrap items-center gap-x-3 gap-y-2">
                <Progress
                    value={(upToDate / targets.length) * 100}
                    aria-label="Devices on the released firmware"
                    class="w-full sm:max-w-md sm:flex-1"
                >
                    <ProgressTrack><ProgressIndicator /></ProgressTrack>
                </Progress>
                <span class="text-sm text-fg-muted">
                    {upToDate} of {plural(targets.length, 'device')} on v{released.version}
                    {#if updatingCount > 0}· {updatingCount} updating{/if}
                    {#if fleet.development_count > 0}· {fleet.development_count} in development{/if}
                    {#if fleet.locked_count > 0}· {fleet.locked_count} locked{/if}
                </span>
            </div>
        {/if}
    </section>

    {#if waitingDevices.length > 0}
        <h2 class="mb-1 text-base font-medium">Quarantine</h2>
        <p class="mb-3 max-w-2xl text-sm text-fg-muted">
            These devices registered themselves with this fleet's provisioning key. They can't connect until you approve
            them.
        </p>
        <div class="scroll-thin mb-8 overflow-x-auto">
            <table class="data-table">
                <thead>
                    <tr>
                        <th>Device</th>
                        <th>Hardware ID</th>
                        <th>Firmware</th>
                        <th>Registered</th>
                        <th>State</th>
                        <th><span class="sr-only">Actions</span></th>
                    </tr>
                </thead>
                <tbody>
                    {#each waitingDevices as device (device.id)}
                        <tr>
                            <td>
                                <a
                                    href={`/devices/${device.id}`}
                                    use:inertia
                                    class="font-medium text-fg underline-offset-4 hover:underline"
                                >
                                    {device.name}
                                </a>
                            </td>
                            <td class="font-mono text-xs text-fg-muted">{device.hardware_id ?? '—'}</td>
                            <td class="font-mono text-xs">v{device.firmware_version || '0.0.0'}</td>
                            <td class="text-fg-muted">{formatRelativeTime(device.created_at)}</td>
                            <td>
                                {#if device.approval === 'denied'}
                                    <Status tone="danger" class="text-xs">Denied</Status>
                                {:else}
                                    <Status tone="warn" class="text-xs">Quarantined</Status>
                                {/if}
                            </td>
                            <td class="text-end whitespace-nowrap">
                                <Button data-size="sm" onclick={() => void decide(device, 'approved')}>Approve</Button>
                                {#if device.approval !== 'denied'}
                                    <Button data-size="sm" class="ms-2" onclick={() => void decide(device, 'denied')}>
                                        Deny
                                    </Button>
                                {/if}
                            </td>
                        </tr>
                    {/each}
                </tbody>
            </table>
        </div>
    {/if}

    <h2 class="mb-3 text-base font-medium">Devices</h2>
    {#if memberDevices.length === 0}
        <div class="panel mb-8 flex flex-col items-center px-6 py-12 text-center">
            <p class="text-base font-medium">No devices in this fleet</p>
            <p class="mt-1 max-w-md text-fg-muted">Move devices here, or name this fleet when you register one.</p>
            <Button data-variant="solid" class="mt-5" onclick={() => (addOpen = true)}>
                <PlusIcon aria-hidden="true" />
                Add devices
            </Button>
        </div>
    {:else}
        <div class="scroll-thin mb-8 overflow-x-auto">
            <table class="data-table">
                <thead>
                    <tr>
                        <th>Device</th>
                        <th>Platform</th>
                        <th>Firmware</th>
                        <th>Development</th>
                        <th>Last seen</th>
                    </tr>
                </thead>
                <tbody>
                    {#each memberDevices as device (device.id)}
                        {@const state = firmwareState(device)}
                        <tr>
                            <td>
                                <Status tone={device.online ? 'live' : 'idle'}>
                                    <a
                                        href={`/devices/${device.id}`}
                                        use:inertia
                                        class="font-medium text-fg underline-offset-4 hover:underline"
                                    >
                                        {device.name}
                                    </a>
                                    <span class="sr-only">{device.online ? 'online' : 'offline'}</span>
                                </Status>
                            </td>
                            <td class="text-fg-muted">{device.platform || 'unknown'}</td>
                            <td>
                                <span class="font-mono text-xs">v{device.firmware_version || '0.0.0'}</span>
                                {#if state.label}
                                    {#if state.tone}
                                        <Status tone={state.tone} class="ms-3 text-xs">{state.label}</Status>
                                    {:else}
                                        <span class="ms-3 text-xs text-fg-muted">{state.label}</span>
                                    {/if}
                                {/if}
                            </td>
                            <td>
                                <Switch
                                    checked={device.development}
                                    onCheckedChange={(checked) => void setDevelopment(device, checked)}
                                    aria-label={`${device.name} is a development device`}
                                >
                                    <SwitchThumb />
                                </Switch>
                            </td>
                            <td class="text-fg-muted">
                                {device.online ? 'Connected' : formatRelativeTime(device.last_seen_at)}
                            </td>
                        </tr>
                    {/each}
                </tbody>
            </table>
        </div>
    {/if}

    <div class="mb-3 flex items-center justify-between gap-4">
        <h2 class="text-base font-medium">Firmware releases</h2>
        <Button onclick={() => (uploadOpen = true)}>
            <UploadIcon aria-hidden="true" />
            Upload firmware
        </Button>
    </div>
    {#if releases.length === 0}
        <div class="panel px-6 py-10 text-center text-fg-muted">
            No firmware uploaded to this fleet yet.
        </div>
    {:else}
        <div class="scroll-thin overflow-x-auto">
            <table class="data-table">
                <thead>
                    <tr>
                        <th>Version</th>
                        <th>File</th>
                        <th>Platform</th>
                        <th>Size</th>
                        <th>Uploaded</th>
                        <th class="w-10"><span class="sr-only">Actions</span></th>
                    </tr>
                </thead>
                <tbody>
                    {#each releases as rel (rel.id)}
                        {@const isReleased = released?.id === rel.id}
                        <tr>
                            <td class="font-mono font-medium">v{rel.version}</td>
                            <td class="max-w-72">
                                <span class="block truncate font-mono text-xs" title={rel.filename}>{rel.filename}</span>
                                {#if rel.notes}
                                    <span class="block truncate text-xs text-fg-muted" title={rel.notes}>{rel.notes}</span>
                                {/if}
                            </td>
                            <td class="text-fg-muted">{rel.platform}</td>
                            <td class="text-fg-muted">{formatBytes(rel.size_bytes)}</td>
                            <td class="text-fg-muted">{formatRelativeTime(rel.created_at)}</td>
                            <td class="text-end">
                                {#if isReleased}
                                    <span class="text-xs text-fg-muted">Released</span>
                                {:else}
                                    <Button
                                        data-size="sm"
                                        disabled={releasingId === rel.id || rollout !== null}
                                        focusableWhenDisabled
                                        onclick={() => void release(rel)}
                                    >
                                        {releasingId === rel.id ? 'Releasing…' : 'Release'}
                                    </Button>
                                {/if}
                            </td>
                        </tr>
                    {/each}
                </tbody>
            </table>
        </div>
    {/if}
</AppShell>

<FleetDialog bind:open={settingsOpen} {fleet} onSaved={handleSaved} />
<AddFleetDevicesDialog bind:open={addOpen} fleet={fleet.name} devices={otherDevices} onAdded={handleAdded} />
<UploadReleaseDialog
    bind:open={uploadOpen}
    fleets={[fleet.name]}
    defaultFleet={fleet.name}
    defaultPlatform={fleet.platform || undefined}
    onUploaded={handleUploaded}
/>
<ConfirmDialog {confirm} />
