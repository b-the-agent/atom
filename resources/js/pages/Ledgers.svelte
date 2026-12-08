<script lang="ts">
    import PlusIcon from '@lucide/svelte/icons/plus';
    import Trash2Icon from '@lucide/svelte/icons/trash-2';
    import { createConfirm } from '@ui-sdk/svelte/alert-dialog';
    import { Button } from '@ui-sdk/svelte/button';
    import { Field, FieldDescription, FieldLabel } from '@ui-sdk/svelte/field';
    import { Listbox, ListboxItem } from '@ui-sdk/svelte/listbox';
    import {
        SegmentedControl,
        SegmentedControlIndicator,
        SegmentedControlItem,
    } from '@ui-sdk/svelte/segmented-control';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import { toast } from '@ui-sdk/svelte/toast';
    import CodeBlock from '@/components/CodeBlock.svelte';
    import ConfirmDialog, { type ConfirmRequest } from '@/components/ConfirmDialog.svelte';
    import CreateLedgerDialog from '@/components/CreateLedgerDialog.svelte';
    import PageHeader from '@/components/PageHeader.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import { ApiError, deleteLedger, deleteLedgerInstance, listLedgerInstances, putLedgerInstance } from '@/lib/api';
    import { formatRelativeTime } from '@/lib/format';
    import { directionLabel, scopeLabel } from '@/lib/ledgers';
    import type { Ledger, LedgerInstance, LedgerSetMode, LedgersProps } from '@/types/deviceos';

    let { ledgers = [], devices = [], fleets = [], canManage = false }: LedgersProps = $props();

    const maxLedgerBytes = 16384;
    const newInstance = '__new__';

    let liveLedgers = $state<Ledger[]>([]);
    let selectedName = $state<string | null>(null);
    let instances = $state<LedgerInstance[]>([]);
    let instancesLoading = $state(false);
    let selectedScope = $state<string | null>(null);
    let newTarget = $state<string | null>(null);
    let draft = $state('{}');
    let setMode = $state<LedgerSetMode>('replace');
    let saving = $state(false);
    let createOpen = $state(false);

    const confirm = createConfirm<ConfirmRequest>();

    $effect(() => {
        liveLedgers = ledgers.map((l) => ({ ...l }));
    });

    $effect(() => {
        if (selectedName !== null) {
            return;
        }
        const fromHash = typeof window !== 'undefined' ? decodeURIComponent(window.location.hash.slice(1)) : '';
        const initial = liveLedgers.find((l) => l.name === fromHash) ?? liveLedgers[0];
        if (initial) {
            selectLedger(initial.name);
        }
    });

    const selected = $derived(liveLedgers.find((l) => l.name === selectedName) ?? null);
    const editable = $derived(selected?.direction === 'cloud_to_device');
    const selectedInstance = $derived(instances.find((i) => i.scope === selectedScope) ?? null);
    const deviceByUid = $derived(new Map(devices.map((d) => [d.uid, d])));

    const targetItems = $derived.by(() => {
        if (!selected) {
            return [];
        }
        const taken = new Set(instances.map((i) => i.scope));
        if (selected.scope === 'device') {
            return devices
                .filter((d) => !taken.has(d.uid))
                .map((d) => ({ value: d.uid, label: `${d.name} · ${d.uid}` }));
        }
        if (selected.scope === 'fleet') {
            return fleets.filter((f) => !taken.has(f)).map((f) => ({ value: f, label: f }));
        }
        return taken.has('team') ? [] : [{ value: 'team', label: 'team' }];
    });

    const draftCheck = $derived.by((): { data: Record<string, unknown> | null; error: string | null } => {
        let parsed: unknown;
        try {
            parsed = JSON.parse(draft);
        } catch (err) {
            return { data: null, error: `Not valid JSON: ${err instanceof Error ? err.message : 'check the syntax'}` };
        }
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
            return { data: null, error: 'A ledger instance is a JSON object, such as {"interval": 60}.' };
        }
        const bytes = new TextEncoder().encode(JSON.stringify(parsed)).length;
        if (bytes > maxLedgerBytes) {
            return { data: null, error: `This is ${bytes} bytes; a ledger instance holds at most ${maxLedgerBytes}.` };
        }
        return { data: parsed as Record<string, unknown>, error: null };
    });

    const saveScope = $derived(selectedScope === newInstance ? newTarget : selectedScope);

    function instanceLabel(scope: string): string {
        const device = deviceByUid.get(scope);
        return device ? device.name : scope;
    }

    function pretty(data: unknown): string {
        return JSON.stringify(data ?? {}, null, 2);
    }

    function selectLedger(name: string) {
        selectedName = name;
        selectedScope = null;
        instances = [];
        if (typeof window !== 'undefined') {
            history.replaceState(history.state, '', `#${encodeURIComponent(name)}`);
        }
        void loadInstances(name);
    }

    async function loadInstances(name: string) {
        instancesLoading = true;
        try {
            const items = await listLedgerInstances(name);
            if (selectedName === name) {
                instances = items;
                if (selectedScope === null && items.length > 0) {
                    selectInstance(items[0].scope);
                }
            }
        } catch (err) {
            toast.error('Instances did not load', {
                description: err instanceof Error ? err.message : 'The server did not answer.',
            });
        } finally {
            instancesLoading = false;
        }
    }

    function selectInstance(scope: string | null) {
        selectedScope = scope;
        if (scope === newInstance) {
            newTarget = targetItems[0]?.value ?? null;
            draft = '{\n  \n}';
            setMode = 'replace';
            return;
        }
        const instance = instances.find((i) => i.scope === scope);
        draft = pretty(instance?.data);
        setMode = 'replace';
    }

    function permissionMessage(err: unknown, fallback: string): string {
        if (err instanceof ApiError && err.status === 403) {
            return 'Only team owners and admins can do this.';
        }
        return err instanceof Error ? err.message : fallback;
    }

    async function save(e: SubmitEvent) {
        e.preventDefault();
        if (!selected || !saveScope || !draftCheck.data) {
            return;
        }
        saving = true;
        try {
            const saved = await putLedgerInstance(selected.name, saveScope, draftCheck.data, setMode);
            instances = [...instances.filter((i) => i.scope !== saved.scope), saved].sort((a, b) =>
                a.scope.localeCompare(b.scope),
            );
            selectedScope = saved.scope;
            draft = pretty(saved.data);
            setMode = 'replace';
            toast.success(`Saved ${selected.name} for ${instanceLabel(saved.scope)}`, {
                description: 'Online devices in scope receive it now; the rest when they reconnect.',
            });
        } catch (err) {
            toast.error('Instance was not saved', { description: permissionMessage(err, 'The server refused it.') });
        } finally {
            saving = false;
        }
    }

    async function removeInstance(instance: LedgerInstance) {
        if (!selected) {
            return;
        }
        const ledger = selected;
        const agreed = await confirm({
            title: `Delete ${instanceLabel(instance.scope)}'s instance?`,
            description: `Its ${ledger.name} data is removed from Atom. Devices keep the copy they already have.`,
            action: 'Delete instance',
            destructive: true,
        });
        if (!agreed) {
            return;
        }
        try {
            await deleteLedgerInstance(ledger.name, instance.scope);
            instances = instances.filter((i) => i.scope !== instance.scope);
            selectInstance(instances[0]?.scope ?? null);
            toast.success('Instance deleted');
        } catch (err) {
            toast.error('Instance was not deleted', { description: permissionMessage(err, 'The server refused it.') });
        }
    }

    async function removeLedger(ledger: Ledger) {
        const agreed = await confirm({
            title: `Delete the ${ledger.name} ledger?`,
            description: 'The ledger and every instance of it are removed. Devices stop receiving updates to it.',
            action: 'Delete ledger',
            destructive: true,
        });
        if (!agreed) {
            return;
        }
        try {
            await deleteLedger(ledger.name);
            liveLedgers = liveLedgers.filter((l) => l.id !== ledger.id);
            selectedName = null;
            instances = [];
            toast.success(`Deleted ${ledger.name}`);
        } catch (err) {
            toast.error('Ledger was not deleted', { description: permissionMessage(err, 'The server refused it.') });
        }
    }

    function handleCreated(ledger: Ledger) {
        liveLedgers = [...liveLedgers, ledger].sort((a, b) => a.name.localeCompare(b.name));
        selectLedger(ledger.name);
        toast.success(`Created ${ledger.name}`);
    }
</script>

<svelte:head>
    <title>Ledgers · Atom</title>
</svelte:head>

<AppShell active="ledgers" crumbs={[{ label: 'Ledgers' }]}>
    <PageHeader title="Ledgers">
        {#snippet meta()}
            JSON documents kept in sync between the cloud and your devices.
            {#if !canManage}
                <span id="manage-hint" class="block text-fg-subtle">Only owners and admins can create or delete ledgers.</span>
            {/if}
        {/snippet}
        {#snippet actions()}
            <Button
                data-variant="solid"
                onclick={() => (createOpen = true)}
                disabled={!canManage}
                focusableWhenDisabled
                aria-describedby={canManage ? undefined : 'manage-hint'}
            >
                <PlusIcon aria-hidden="true" />
                New ledger
            </Button>
        {/snippet}
    </PageHeader>

    {#if liveLedgers.length === 0}
        <div class="panel px-6 py-12 text-center">
            <p class="text-base font-medium">No ledgers yet</p>
            <p class="mx-auto mt-1 max-w-md text-fg-muted">
                A ledger holds JSON settings the cloud sends to devices, or state devices report back, with one copy per
                device, fleet or team.
            </p>
        </div>
    {:else}
        <div class="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
            <div class="panel scroll-thin overflow-x-auto">
                <table class="data-table">
                    <thead>
                        <tr>
                            <th>Name</th>
                            <th>Scope</th>
                            <th>Direction</th>
                        </tr>
                    </thead>
                    <tbody>
                        {#each liveLedgers as ledger (ledger.id)}
                            <tr class={ledger.name === selectedName ? 'bg-hover hover:bg-hover!' : ''}>
                                <td class="max-w-64 py-2">
                                    <button
                                        type="button"
                                        class="cursor-pointer font-mono text-fg underline-offset-4 hover:underline"
                                        aria-current={ledger.name === selectedName ? 'true' : undefined}
                                        onclick={() => selectLedger(ledger.name)}
                                    >
                                        {ledger.name}
                                    </button>
                                    {#if ledger.description}
                                        <p class="truncate text-xs text-fg-muted" title={ledger.description}>
                                            {ledger.description}
                                        </p>
                                    {/if}
                                </td>
                                <td class="text-fg-muted">{scopeLabel[ledger.scope]}</td>
                                <td class="text-fg-muted">{directionLabel[ledger.direction]}</td>
                            </tr>
                        {/each}
                    </tbody>
                </table>
            </div>

            {#if selected}
                <section aria-labelledby="ledger-heading" class="panel min-w-0">
                    <div class="flex flex-wrap items-start justify-between gap-3 border-b border-line p-4">
                        <div class="min-w-0">
                            <h2 id="ledger-heading" class="truncate font-mono text-base text-fg">{selected.name}</h2>
                            <p class="mt-0.5 text-xs text-fg-muted">
                                {scopeLabel[selected.scope]} scope · {directionLabel[selected.direction]}
                            </p>
                            {#if selected.description}
                                <p class="mt-2 max-w-xl text-fg-muted">{selected.description}</p>
                            {/if}
                        </div>
                        <Button
                            data-variant="destructive"
                            data-size="sm"
                            disabled={!canManage}
                            focusableWhenDisabled
                            aria-describedby={canManage ? undefined : 'manage-hint'}
                            onclick={() => void removeLedger(selected)}
                        >
                            <Trash2Icon aria-hidden="true" />
                            Delete ledger
                        </Button>
                    </div>

                    <div class="grid md:grid-cols-[13rem_minmax(0,1fr)]">
                        <div class="border-b border-line md:border-e md:border-b-0">
                            <p class="px-3 pt-3 pb-1.5 text-xs font-medium text-fg-muted">Instances</p>
                            {#if instancesLoading && instances.length === 0}
                                <p class="px-3 pb-3 text-xs text-fg-subtle">Loading…</p>
                            {:else if instances.length === 0}
                                <p class="px-3 pb-3 text-xs text-fg-subtle">
                                    {editable ? 'None yet. Add one to send data to devices.' : 'No device has written it yet.'}
                                </p>
                            {/if}
                            {#if instances.length > 0}
                                <Listbox
                                    aria-label={`Instances of ${selected.name}`}
                                    value={selectedScope === newInstance ? null : selectedScope}
                                    onValueChange={(value) => selectInstance(value as string | null)}
                                >
                                    {#each instances as instance (instance.scope)}
                                        <ListboxItem
                                            value={instance.scope}
                                            class="flex cursor-default flex-col items-start gap-0 rounded-none px-3 py-1.5 data-highlighted:bg-raised data-selected:bg-hover"
                                        >
                                            <span class="max-w-full truncate">{instanceLabel(instance.scope)}</span>
                                            <span class="max-w-full truncate font-mono text-xs text-fg-subtle">
                                                {instance.scope === instanceLabel(instance.scope)
                                                    ? formatRelativeTime(instance.updated_at)
                                                    : instance.scope}
                                            </span>
                                        </ListboxItem>
                                    {/each}
                                </Listbox>
                            {/if}
                            {#if editable}
                                <div class="p-3">
                                    <Button
                                        data-size="sm"
                                        class="w-full"
                                        disabled={targetItems.length === 0}
                                        aria-pressed={selectedScope === newInstance}
                                        onclick={() => selectInstance(newInstance)}
                                    >
                                        <PlusIcon aria-hidden="true" />
                                        New instance
                                    </Button>
                                </div>
                            {/if}
                        </div>

                        <div class="min-w-0 p-4">
                            {#if selectedScope === null}
                                <p class="py-10 text-center text-fg-muted">
                                    {instances.length > 0 ? 'Select an instance to read its data.' : 'Nothing to show yet.'}
                                </p>
                            {:else if editable}
                                <form onsubmit={save} class="flex flex-col gap-4">
                                    {#if selectedScope === newInstance}
                                        <Field>
                                            <FieldLabel>{scopeLabel[selected.scope]}</FieldLabel>
                                            <Select bind:value={newTarget} items={targetItems}>
                                                <SelectTrigger class="justify-between font-mono">
                                                    <SelectValue class="truncate" placeholder="Choose where it applies" />
                                                </SelectTrigger>
                                                <SelectContent>
                                                    {#each targetItems as item (item.value)}
                                                        <SelectItem value={item.value} class="font-mono">{item.label}</SelectItem>
                                                    {/each}
                                                </SelectContent>
                                            </Select>
                                        </Field>
                                    {:else if selectedInstance}
                                        <dl class="grid grid-cols-[6rem_minmax(0,1fr)] gap-y-1 text-sm">
                                            <dt class="text-fg-muted">Instance</dt>
                                            <dd class="truncate font-mono text-xs leading-5">{selectedInstance.scope}</dd>
                                            <dt class="text-fg-muted">Updated</dt>
                                            <dd class="truncate text-xs leading-5">
                                                <span class="font-mono">{formatRelativeTime(selectedInstance.updated_at)}</span>
                                                {#if selectedInstance.updated_by}
                                                    <span class="text-fg-muted">by {selectedInstance.updated_by}</span>
                                                {/if}
                                            </dd>
                                        </dl>
                                    {/if}

                                    <Field invalid={draftCheck.error ? true : undefined}>
                                        <FieldLabel>Data</FieldLabel>
                                        <Textarea
                                            bind:value={draft}
                                            rows={10}
                                            spellcheck={false}
                                            class="font-mono text-xs leading-relaxed"
                                        />
                                        {#if draftCheck.error}
                                            <p role="alert" class="text-xs text-danger">{draftCheck.error}</p>
                                        {/if}
                                    </Field>

                                    {#if selectedScope !== newInstance}
                                        <Field>
                                            <FieldLabel>When saving</FieldLabel>
                                            <SegmentedControl bind:value={setMode} class="w-fit">
                                                <SegmentedControlIndicator />
                                                <SegmentedControlItem value="replace">Replace</SegmentedControlItem>
                                                <SegmentedControlItem value="merge">Merge</SegmentedControlItem>
                                            </SegmentedControl>
                                            <FieldDescription>
                                                {setMode === 'replace'
                                                    ? 'The instance becomes exactly this document.'
                                                    : 'Keys in this document overwrite the stored ones; other stored keys stay.'}
                                            </FieldDescription>
                                        </Field>
                                    {/if}

                                    <div class="flex flex-wrap justify-end gap-2">
                                        {#if selectedInstance}
                                            <Button
                                                data-variant="destructive"
                                                class="me-auto"
                                                onclick={() => void removeInstance(selectedInstance)}
                                            >
                                                Delete instance
                                            </Button>
                                        {/if}
                                        {#if selectedInstance}
                                            <Button onclick={() => selectInstance(selectedInstance.scope)}>Revert</Button>
                                        {/if}
                                        <Button
                                            type="submit"
                                            data-variant="solid"
                                            disabled={saving || Boolean(draftCheck.error) || !saveScope}
                                            focusableWhenDisabled
                                        >
                                            {saving ? 'Saving…' : 'Save and sync'}
                                        </Button>
                                    </div>
                                </form>
                            {:else if selectedInstance}
                                <dl class="grid grid-cols-[6rem_minmax(0,1fr)] gap-y-1 text-sm">
                                    <dt class="text-fg-muted">Instance</dt>
                                    <dd class="truncate font-mono text-xs leading-5">{selectedInstance.scope}</dd>
                                    <dt class="text-fg-muted">Updated</dt>
                                    <dd class="truncate text-xs leading-5">
                                        <span class="font-mono">{formatRelativeTime(selectedInstance.updated_at)}</span>
                                        {#if selectedInstance.updated_by}
                                            <span class="text-fg-muted">by {selectedInstance.updated_by}</span>
                                        {/if}
                                    </dd>
                                </dl>
                                <p class="mt-4 mb-1.5 text-xs font-medium text-fg-muted">Data, written by the device</p>
                                <CodeBlock code={pretty(selectedInstance.data)} label="Copy data" class="max-h-96" />
                                <div class="mt-4 flex items-center justify-between gap-3">
                                    <p class="text-xs text-fg-subtle">Device-to-cloud ledgers are read-only here.</p>
                                    <Button data-variant="destructive" onclick={() => void removeInstance(selectedInstance)}>
                                        Delete instance
                                    </Button>
                                </div>
                            {/if}
                        </div>
                    </div>
                </section>
            {/if}
        </div>
    {/if}
</AppShell>

<CreateLedgerDialog bind:open={createOpen} onCreated={handleCreated} />

<ConfirmDialog {confirm} />
