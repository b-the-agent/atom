<script lang="ts">
    import { inertia } from '@inertiajs/svelte';
    import { createConfirm } from '@ui-sdk/svelte/alert-dialog';
    import { Button } from '@ui-sdk/svelte/button';
    import { Field, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { toast } from '@ui-sdk/svelte/toast';
    import ConfirmDialog, { type ConfirmRequest } from '@/components/ConfirmDialog.svelte';
    import PageHeader from '@/components/PageHeader.svelte';
    import Status from '@/components/Status.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import { abortRollout, continueRollout, getRollout } from '@/lib/api';
    import { formatRelativeTime } from '@/lib/format';
    import {
        checkTone,
        currentWave,
        formatSoak,
        isFinished,
        memberLabel,
        memberTone,
        rolloutTone,
        statusLabel,
        waveSelector,
        waveTone,
    } from '@/lib/rollouts';
    import { TelemetrySocket } from '@/lib/ws';
    import type { ConnectionState, Rollout, RolloutShowProps } from '@/types/atom';

    let { rollout }: RolloutShowProps = $props();

    // svelte-ignore state_referenced_locally
    let live = $state<Rollout>({ ...rollout });
    let connectionState = $state<ConnectionState>('disconnected');
    let note = $state('');
    let acting = $state(false);
    let actionError = $state<string | null>(null);

    const confirm = createConfirm<ConfirmRequest>();

    $effect(() => {
        live = { ...rollout };
    });

    async function refresh() {
        try {
            live = (await getRollout(live.id)).rollout;
        } catch {
            // The next event or poll tries again.
        }
    }

    $effect(() => {
        const id = rollout.id;
        const ws = new TelemetrySocket({
            prefix: 'rollout/',
            onStateChange: (state) => (connectionState = state),
            onEvent: (event) => {
                try {
                    if ((JSON.parse(event.data) as { rollout_id?: number }).rollout_id === id) {
                        void refresh();
                    }
                } catch {
                    // Not a rollout payload.
                }
            },
            onOtaStatus: (frame) => {
                if (live.waves?.some((w) => w.members?.some((m) => m.device_id === frame.device_id))) {
                    void refresh();
                }
            },
        });
        ws.connect();
        return () => ws.close();
    });

    // Installs and soaks advance on the server's tick without an event of their own.
    $effect(() => {
        if (live.status !== 'running') {
            return;
        }
        const timer = setInterval(() => void refresh(), 5000);
        return () => clearInterval(timer);
    });

    const waves = $derived(live.waves ?? []);
    const current = $derived(currentWave(live));
    const finished = $derived(isFinished(live));

    async function proceed() {
        acting = true;
        actionError = null;
        try {
            live = (await continueRollout(live.id, note.trim())).rollout;
            note = '';
            toast.success('Rollout continued');
        } catch (err) {
            actionError = err instanceof Error ? err.message : 'The rollout did not continue.';
        } finally {
            acting = false;
        }
    }

    async function abort() {
        const agreed = await confirm({
            title: `Abort the v${live.release_version} rollout?`,
            description:
                'Devices that have not started the update lose the offer. Devices that already installed it keep it. An aborted rollout cannot be resumed.',
            action: 'Abort rollout',
            destructive: true,
        });
        if (!agreed) {
            return;
        }

        acting = true;
        actionError = null;
        try {
            live = (await abortRollout(live.id, note.trim())).rollout;
            note = '';
            toast.success('Rollout aborted');
        } catch (err) {
            actionError = err instanceof Error ? err.message : 'The rollout was not aborted.';
        } finally {
            acting = false;
        }
    }

    function formatDate(iso: string | null | undefined): string {
        if (!iso) {
            return '—';
        }
        const date = new Date(iso);
        return Number.isNaN(date.getTime())
            ? '—'
            : date.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
    }
</script>

<svelte:head>
    <title>v{live.release_version} rollout · Atom</title>
</svelte:head>

<AppShell
    active="rollouts"
    crumbs={[{ label: 'Rollouts', href: '/rollouts' }, { label: `v${live.release_version ?? ''} to ${live.fleet || 'default'}` }]}
    {connectionState}
>
    <PageHeader title={`v${live.release_version ?? ''} to ${live.fleet || 'default'}`}>
        {#snippet meta()}
            <span class="font-mono text-xs">{live.uid}</span>
            · started by {live.created_by || 'unknown'}
            <span title={formatDate(live.created_at)}>{formatRelativeTime(live.created_at)}</span>
        {/snippet}
        {#snippet actions()}
            <Status tone={rolloutTone(live.status)} class="me-2">{statusLabel(live.status)}</Status>
            {#if live.status === 'running'}
                <Button data-variant="destructive" disabled={acting} focusableWhenDisabled onclick={() => void abort()}>
                    Abort
                </Button>
            {/if}
        {/snippet}
    </PageHeader>

    {#if live.status === 'waiting' || live.status === 'halted'}
        {@const halted = live.status === 'halted'}
        <section
            aria-labelledby="decision-heading"
            class={['panel mb-6 flex flex-col gap-3 p-4', halted ? 'border-danger/60' : 'border-warn/60']}
        >
            <div>
                <h2 id="decision-heading" class="font-medium">
                    {#if halted}
                        Wave {live.current_wave + 1} failed its checks
                    {:else}
                        Wave {live.current_wave + 1} is waiting for you
                    {/if}
                </h2>
                {#if halted}
                    <p class="mt-1 text-danger">{live.halted_reason}</p>
                    <p class="mt-1 text-fg-muted">
                        Continue anyway to accept the failure and start the next wave, or abort to stop offering the
                        release.
                    </p>
                {:else}
                    <p class="mt-1 text-fg-muted">
                        {current?.name} passed its automatic checks. Continue to start
                        {live.current_wave + 1 < waves.length ? `wave ${live.current_wave + 2}` : 'the end of the rollout'}.
                    </p>
                {/if}
            </div>
            <div class="flex flex-wrap items-end gap-3">
                <Field class="min-w-0 flex-1 basis-72">
                    <FieldLabel>Note (optional)</FieldLabel>
                    <Input
                        bind:value={note}
                        placeholder={halted ? 'Why this is safe to continue' : 'What you checked'}
                        maxlength={2000}
                    />
                </Field>
                {#if halted}
                    <Button disabled={acting} focusableWhenDisabled onclick={() => void proceed()}>Continue anyway</Button>
                    <Button data-variant="destructive" disabled={acting} focusableWhenDisabled onclick={() => void abort()}>
                        Abort rollout
                    </Button>
                {:else}
                    <Button data-variant="solid" disabled={acting} focusableWhenDisabled onclick={() => void proceed()}>
                        {acting ? 'Continuing…' : 'Continue'}
                    </Button>
                    <Button data-variant="destructive" disabled={acting} focusableWhenDisabled onclick={() => void abort()}>
                        Abort
                    </Button>
                {/if}
            </div>
            {#if actionError}
                <p role="alert" class="text-xs text-danger">{actionError}</p>
            {/if}
        </section>
    {:else if live.status === 'aborted' && live.halted_reason}
        <p class="panel mb-6 px-4 py-3 text-fg-muted">
            {statusLabel(live.halted_reason)} · <span title={formatDate(live.finished_at)}>{formatRelativeTime(live.finished_at)}</span>
        </p>
    {:else if live.status === 'completed'}
        <p class="panel mb-6 px-4 py-3 text-fg-muted">
            Every wave passed. Finished <span title={formatDate(live.finished_at)}>{formatRelativeTime(live.finished_at)}</span>.
        </p>
    {/if}

    <ol class="flex flex-col gap-6">
        {#each waves as wave, index (wave.id)}
            {@const isCurrent = !finished && index === live.current_wave}
            {@const members = wave.members ?? []}
            <li
                aria-current={isCurrent ? 'step' : undefined}
                class={['panel', isCurrent ? 'border-line-strong' : '', wave.status === 'pending' ? 'opacity-70' : '']}
            >
                <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-b border-line px-4 py-3">
                    <h2 class="font-medium">
                        <span class="text-fg-muted">Wave {index + 1}</span>
                        <span class="ms-2">{wave.name}</span>
                    </h2>
                    <Status tone={waveTone(wave.status)}>{statusLabel(wave.status)}</Status>
                </div>

                <dl class="flex flex-wrap gap-x-6 gap-y-1 px-4 pt-3 text-xs">
                    <div class="flex gap-1.5"><dt class="text-fg-muted">Devices</dt><dd>{waveSelector(wave)}</dd></div>
                    <div class="flex gap-1.5">
                        <dt class="text-fg-muted">Soak</dt>
                        <dd class="font-mono">{formatSoak(wave.soak_seconds)}</dd>
                    </div>
                    {#if wave.status !== 'pending'}
                        <div class="flex gap-1.5">
                            <dt class="text-fg-muted">Needs</dt>
                            <dd>{wave.min_devices} installed, {wave.max_failures} failures allowed</dd>
                        </div>
                    {/if}
                    {#if wave.started_at}
                        <div class="flex gap-1.5">
                            <dt class="text-fg-muted">Started</dt>
                            <dd title={formatDate(wave.started_at)}>{formatRelativeTime(wave.started_at)}</dd>
                        </div>
                    {/if}
                </dl>

                {#if wave.continued_by}
                    <p class="mx-4 mt-3 border-s-2 border-line-strong ps-3 text-sm">
                        <span class="text-fg-muted">Continued by</span>
                        {wave.continued_by}
                        {#if wave.finished_at}
                            <span class="text-fg-muted" title={formatDate(wave.finished_at)}>
                                {formatRelativeTime(wave.finished_at)}
                            </span>
                        {/if}
                        {#if wave.note}
                            <span class="mt-0.5 block text-fg-muted">“{wave.note}”</span>
                        {/if}
                    </p>
                {/if}

                {#if wave.status === 'pending'}
                    <p class="px-4 py-3 text-fg-muted">
                        {finished ? 'Never started.' : `Starts after wave ${index} passes.`} Checks:
                        {#each wave.checks.length ? wave.checks : ['none'] as check, i (check)}
                            <span class="font-mono text-xs text-fg">{check}</span>{i < wave.checks.length - 1 ? ', ' : ''}
                        {/each}
                    </p>
                {:else}
                    <div class="grid gap-x-6 gap-y-4 p-4 xl:grid-cols-2">
                        <section aria-label={`Wave ${index + 1} checks`} class="min-w-0">
                            <h3 class="panel-title mb-2">Checks</h3>
                            <div class="scroll-thin overflow-x-auto">
                                <table class="data-table">
                                    <thead>
                                        <tr><th>Check</th><th>Result</th><th>Detail</th></tr>
                                    </thead>
                                    <tbody>
                                        {#each wave.results as result (result.check)}
                                            <tr>
                                                <td class="font-mono text-xs">{result.check}</td>
                                                <td><Status tone={checkTone(result.status)}>{statusLabel(result.status)}</Status></td>
                                                <td class="min-w-48 text-xs whitespace-normal text-fg-muted">
                                                    {#if result.device}
                                                        <span class={result.status === 'failed' ? 'text-danger' : 'text-fg'}>
                                                            {result.device}:
                                                        </span>
                                                    {/if}
                                                    {result.detail || '—'}
                                                </td>
                                            </tr>
                                        {:else}
                                            <tr><td colspan="3" class="text-fg-muted">No results yet.</td></tr>
                                        {/each}
                                    </tbody>
                                </table>
                            </div>
                        </section>

                        <section aria-label={`Wave ${index + 1} devices`} class="min-w-0">
                            <h3 class="panel-title mb-2">Devices</h3>
                            <div class="scroll-thin overflow-x-auto">
                                <table class="data-table">
                                    <thead>
                                        <tr><th>Device</th><th>Firmware</th><th>Update</th><th>Updated</th></tr>
                                    </thead>
                                    <tbody>
                                        {#each members as member (member.device_id)}
                                            <tr>
                                                <td>
                                                    <Status tone={member.online ? 'live' : 'idle'}>
                                                        <a
                                                            href={`/devices/${member.device_id}`}
                                                            use:inertia
                                                            class="font-medium text-fg underline-offset-4 hover:underline"
                                                        >
                                                            {member.name}
                                                        </a>
                                                        <span class="sr-only">{member.online ? 'online' : 'offline'}</span>
                                                    </Status>
                                                </td>
                                                <td class="font-mono text-xs">v{member.firmware_version || '0.0.0'}</td>
                                                <td class="min-w-40 whitespace-normal">
                                                    <Status tone={memberTone(member.status)}>{memberLabel(member.status)}</Status>
                                                    {#if member.error}
                                                        <span
                                                            class={[
                                                                'ms-2 text-xs',
                                                                member.status === 'failed' ? 'text-danger' : 'text-fg-muted',
                                                            ]}
                                                        >
                                                            {member.error}
                                                        </span>
                                                    {/if}
                                                </td>
                                                <td class="text-fg-muted">{member.updated_at ? formatRelativeTime(member.updated_at) : '—'}</td>
                                            </tr>
                                        {:else}
                                            <tr><td colspan="4" class="text-fg-muted">No devices in the fleet matched this wave.</td></tr>
                                        {/each}
                                    </tbody>
                                </table>
                            </div>
                        </section>
                    </div>
                {/if}
            </li>
        {/each}
    </ol>
</AppShell>

<ConfirmDialog {confirm} />
