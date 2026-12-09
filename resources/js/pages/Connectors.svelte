<script lang="ts">
    import KeyRoundIcon from '@lucide/svelte/icons/key-round';
    import PlusIcon from '@lucide/svelte/icons/plus';
    import RefreshCwIcon from '@lucide/svelte/icons/refresh-cw';
    import Trash2Icon from '@lucide/svelte/icons/trash-2';
    import { createConfirm } from '@ui-sdk/svelte/alert-dialog';
    import { Button } from '@ui-sdk/svelte/button';
    import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/svelte/tabs';
    import { toast } from '@ui-sdk/svelte/toast';
    import ConfirmDialog, { type ConfirmRequest } from '@/components/ConfirmDialog.svelte';
    import ConnectorGrantDialog from '@/components/ConnectorGrantDialog.svelte';
    import ConnectorOperationDialog from '@/components/ConnectorOperationDialog.svelte';
    import CreateConnectorDialog from '@/components/CreateConnectorDialog.svelte';
    import PageHeader from '@/components/PageHeader.svelte';
    import RotateConnectorSecretDialog from '@/components/RotateConnectorSecretDialog.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import {
        authLabel,
        deleteConnector,
        deleteConnectorGrant,
        deleteConnectorOperation,
        failureMessage,
        listConnectorRequests,
    } from '@/lib/connectors';
    import { formatBytes, formatRelativeTime } from '@/lib/format';
    import type {
        Connector,
        ConnectorGrant,
        ConnectorOperation,
        ConnectorRequest,
        ConnectorsProps,
    } from '@/types/atom';

    let {
        connectors = [],
        operations = [],
        grants = [],
        devices = [],
        fleets = [],
        tags = [],
        apiTokens = [],
        canManage = false,
    }: ConnectorsProps = $props();

    let liveConnectors = $state<Connector[]>([]);
    let liveOperations = $state<ConnectorOperation[]>([]);
    let liveGrants = $state<ConnectorGrant[]>([]);
    let selectedName = $state<string | null>(null);
    let pane = $state('operations');
    let requests = $state<ConnectorRequest[]>([]);
    let requestsLoading = $state(false);
    let requestsFor = $state<string | null>(null);

    let createOpen = $state(false);
    let rotateOpen = $state(false);
    let rotating = $state<Connector | null>(null);
    let operationOpen = $state(false);
    let grantOpen = $state(false);

    const confirm = createConfirm<ConfirmRequest>();

    $effect(() => {
        liveConnectors = connectors.map((c) => ({ ...c }));
        liveOperations = operations.map((o) => ({ ...o }));
        liveGrants = grants.map((g) => ({ ...g }));
    });

    $effect(() => {
        if (selectedName !== null) {
            return;
        }
        const fromHash = typeof window !== 'undefined' ? decodeURIComponent(window.location.hash.slice(1)) : '';
        const initial = liveConnectors.find((c) => c.name === fromHash) ?? liveConnectors[0];
        if (initial) {
            select(initial.name);
        }
    });

    $effect(() => {
        if (pane === 'calls' && selectedName !== null && requestsFor !== selectedName) {
            void loadRequests(selectedName);
        }
    });

    const selected = $derived(liveConnectors.find((c) => c.name === selectedName) ?? null);
    const selectedOperations = $derived(liveOperations.filter((o) => o.connector_id === selected?.id));
    const selectedGrants = $derived(liveGrants.filter((g) => g.connector_id === selected?.id));
    const operationById = $derived(new Map(liveOperations.map((o) => [o.id, o])));
    const deviceById = $derived(new Map(devices.map((d) => [d.id, d])));
    const tokenById = $derived(new Map(apiTokens.map((t) => [t.id, t])));

    function select(name: string) {
        selectedName = name;
        if (typeof window !== 'undefined') {
            history.replaceState(history.state, '', `#${encodeURIComponent(name)}`);
        }
    }

    async function loadRequests(name: string) {
        requestsLoading = true;
        requestsFor = name;
        try {
            const items = await listConnectorRequests(name);
            if (selectedName === name) {
                requests = items;
            }
        } catch (err) {
            toast.error('Recent calls did not load', { description: failureMessage(err, 'The server did not answer.') });
        } finally {
            requestsLoading = false;
        }
    }

    function grantSubject(grant: ConnectorGrant): { kind: string; name: string | null } {
        if (grant.fleet !== null) {
            return { kind: 'Fleet', name: grant.fleet };
        }
        if (grant.tag !== null) {
            return { kind: 'Tag', name: grant.tag };
        }
        if (grant.device_id !== null) {
            return { kind: 'Device', name: deviceById.get(grant.device_id)?.name ?? `#${grant.device_id}` };
        }
        if (grant.api_token_id !== null) {
            return { kind: 'API token', name: tokenById.get(grant.api_token_id)?.name ?? `#${grant.api_token_id}` };
        }
        return { kind: 'All devices', name: null };
    }

    function queryText(query: Record<string, string>): string {
        return new URLSearchParams(query).toString().replaceAll('%7B', '{').replaceAll('%7D', '}');
    }

    function statusClass(request: ConnectorRequest): string {
        return request.status === 0 || request.status >= 400 ? 'text-danger' : 'text-fg';
    }

    async function removeConnector(connector: Connector) {
        const agreed = await confirm({
            title: `Delete the ${connector.name} connector?`,
            description:
                'Its secret, operations and grants are removed. Devices that call its operations get an error from now on.',
            action: 'Delete connector',
            destructive: true,
        });
        if (!agreed) {
            return;
        }
        try {
            await deleteConnector(connector.name);
            liveConnectors = liveConnectors.filter((c) => c.id !== connector.id);
            liveOperations = liveOperations.filter((o) => o.connector_id !== connector.id);
            liveGrants = liveGrants.filter((g) => g.connector_id !== connector.id);
            selectedName = null;
            requests = [];
            requestsFor = null;
            toast.success(`Deleted ${connector.name}`);
        } catch (err) {
            toast.error('Connector was not deleted', { description: failureMessage(err, 'The server refused it.') });
        }
    }

    async function removeOperation(operation: ConnectorOperation) {
        const agreed = await confirm({
            title: `Delete the ${operation.name} operation?`,
            description: 'Devices that invoke it get an error from now on. Grants for it are removed too.',
            action: 'Delete operation',
            destructive: true,
        });
        if (!agreed) {
            return;
        }
        try {
            await deleteConnectorOperation(operation.name);
            liveOperations = liveOperations.filter((o) => o.id !== operation.id);
            liveGrants = liveGrants.filter((g) => g.operation_id !== operation.id);
            toast.success(`Deleted ${operation.name}`);
        } catch (err) {
            toast.error('Operation was not deleted', { description: failureMessage(err, 'The server refused it.') });
        }
    }

    async function removeGrant(grant: ConnectorGrant) {
        const subject = grantSubject(grant);
        const agreed = await confirm({
            title: 'Delete this grant?',
            description: `${subject.kind}${subject.name ? ` ${subject.name}` : ''} can no longer use it, unless another grant covers them.`,
            action: 'Delete grant',
            destructive: true,
        });
        if (!agreed) {
            return;
        }
        try {
            await deleteConnectorGrant(grant.id);
            liveGrants = liveGrants.filter((g) => g.id !== grant.id);
            toast.success('Grant deleted');
        } catch (err) {
            toast.error('Grant was not deleted', { description: failureMessage(err, 'The server refused it.') });
        }
    }

    function handleCreated(connector: Connector) {
        liveConnectors = [...liveConnectors, connector].sort((a, b) => a.name.localeCompare(b.name));
        select(connector.name);
        toast.success(`Created ${connector.name}`, { description: 'Add an operation, then grant devices access to it.' });
    }

    function handleRotated(connector: Connector) {
        liveConnectors = liveConnectors.map((c) => (c.id === connector.id ? connector : c));
        toast.success(`Rotated ${connector.name}'s secret`);
    }

    function openRotate(connector: Connector) {
        rotating = connector;
        rotateOpen = true;
    }
</script>

<svelte:head>
    <title>Connectors · Atom</title>
</svelte:head>

<AppShell active="connectors" crumbs={[{ label: 'Connectors' }]}>
    <PageHeader title="Connectors">
        {#snippet meta()}
            Credentials for outside services. Devices call them by name; the secret never leaves Atom.
        {/snippet}
        {#snippet actions()}
            {#if canManage}
                <Button data-variant="solid" onclick={() => (createOpen = true)}>
                    <PlusIcon aria-hidden="true" />
                    New connector
                </Button>
            {/if}
        {/snippet}
    </PageHeader>

    {#if !canManage}
        <div class="panel px-6 py-12 text-center">
            <p class="text-base font-medium">Only owners and admins can see connectors</p>
            <p class="mx-auto mt-1 max-w-md text-fg-muted">
                Connectors hold your team's credentials for outside services. Ask an owner or admin to add one or to grant
                your devices access.
            </p>
        </div>
    {:else if liveConnectors.length === 0}
        <div class="panel px-6 py-12 text-center">
            <p class="text-base font-medium">No connectors yet</p>
            <p class="mx-auto mt-1 max-w-md text-fg-muted">
                A connector stores an API key for a service such as an AI gateway or a scraper. You save named operations on
                it, and grants decide which devices and apps may call them, and how often.
            </p>
        </div>
    {:else}
        <div class="flex flex-col gap-6">
            <div class="panel scroll-thin overflow-x-auto">
                <table class="data-table">
                    <thead>
                        <tr>
                            <th>Name</th>
                            <th>Base URL</th>
                            <th>Authentication</th>
                            <th>Secret</th>
                            <th class="text-right">Operations</th>
                            <th><span class="sr-only">Actions</span></th>
                        </tr>
                    </thead>
                    <tbody>
                        {#each liveConnectors as connector (connector.id)}
                            <tr class={connector.name === selectedName ? 'bg-hover hover:bg-hover!' : ''}>
                                <td>
                                    <button
                                        type="button"
                                        class="cursor-pointer font-mono text-fg underline-offset-4 hover:underline"
                                        aria-current={connector.name === selectedName ? 'true' : undefined}
                                        onclick={() => select(connector.name)}
                                    >
                                        {connector.name}
                                    </button>
                                </td>
                                <td class="max-w-80 truncate font-mono text-xs text-fg-muted" title={connector.base_url}>
                                    {connector.base_url}
                                </td>
                                <td class="text-fg-muted">
                                    {authLabel[connector.auth_type]}
                                    {#if connector.auth_name}
                                        <span class="font-mono text-xs">{connector.auth_name}</span>
                                    {/if}
                                </td>
                                <td class="font-mono text-xs text-fg-muted">
                                    {connector.auth_type === 'none' ? '—' : connector.secret_hint}
                                </td>
                                <td class="text-right font-mono text-xs text-fg-muted">
                                    {liveOperations.filter((o) => o.connector_id === connector.id).length}
                                </td>
                                <td class="w-px px-2!">
                                    <div class="flex justify-end gap-1">
                                        {#if connector.auth_type !== 'none'}
                                            <Button data-size="sm" onclick={() => openRotate(connector)}>
                                                <KeyRoundIcon aria-hidden="true" />
                                                Rotate secret
                                            </Button>
                                        {/if}
                                        <Button
                                            data-variant="ghost"
                                            data-size="sm"
                                            aria-label={`Delete ${connector.name}`}
                                            title={`Delete ${connector.name}`}
                                            onclick={() => void removeConnector(connector)}
                                        >
                                            <Trash2Icon aria-hidden="true" />
                                        </Button>
                                    </div>
                                </td>
                            </tr>
                        {/each}
                    </tbody>
                </table>
            </div>

            {#if selected}
                <section aria-labelledby="connector-heading" class="panel min-w-0">
                    <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1 px-4 pt-4">
                        <h2 id="connector-heading" class="truncate font-mono text-base text-fg">{selected.name}</h2>
                        <p class="min-w-0 truncate font-mono text-xs text-fg-muted">{selected.base_url}</p>
                    </div>

                    <Tabs bind:value={pane} class="mt-2 min-w-0">
                        <TabsList aria-label={`${selected.name} details`} class="px-4">
                            <TabsTab value="operations">
                                Operations <span class="font-mono text-xs text-fg-subtle">{selectedOperations.length}</span>
                            </TabsTab>
                            <TabsTab value="grants">
                                Grants <span class="font-mono text-xs text-fg-subtle">{selectedGrants.length}</span>
                            </TabsTab>
                            <TabsTab value="calls">Recent calls</TabsTab>
                        </TabsList>

                        <TabsPanel value="operations">
                            <div class="flex flex-wrap items-center justify-between gap-3 p-4">
                                <p class="text-xs text-fg-muted">Named calls devices invoke with a few arguments.</p>
                                <Button data-size="sm" onclick={() => (operationOpen = true)}>
                                    <PlusIcon aria-hidden="true" />
                                    New operation
                                </Button>
                            </div>
                            {#if selectedOperations.length === 0}
                                <p class="border-t border-line px-4 py-8 text-center text-fg-muted">
                                    No operations yet. Add one so devices can call {selected.name} by name.
                                </p>
                            {:else}
                                <div class="scroll-thin overflow-x-auto">
                                    <table class="data-table">
                                        <thead>
                                            <tr>
                                                <th>Name</th>
                                                <th>Request</th>
                                                <th>Body</th>
                                                <th>Result path</th>
                                                <th class="text-right">Max bytes</th>
                                                <th><span class="sr-only">Actions</span></th>
                                            </tr>
                                        </thead>
                                        <tbody>
                                            {#each selectedOperations as operation (operation.id)}
                                                <tr>
                                                    <td class="max-w-64 py-2">
                                                        <p class="truncate font-mono text-fg">{operation.name}</p>
                                                        {#if operation.description}
                                                            <p class="truncate text-xs text-fg-muted" title={operation.description}>
                                                                {operation.description}
                                                            </p>
                                                        {/if}
                                                    </td>
                                                    <td class="max-w-96 truncate font-mono text-xs">
                                                        <span class="text-fg-muted">{operation.method}</span>
                                                        <span title={operation.path}>{operation.path}</span>{#if Object.keys(operation.query ?? {}).length > 0}<span
                                                                class="text-fg-muted">?{queryText(operation.query)}</span
                                                            >{/if}
                                                    </td>
                                                    <td class="max-w-64 truncate font-mono text-xs text-fg-muted" title={operation.body}>
                                                        {operation.body || '—'}
                                                    </td>
                                                    <td class="font-mono text-xs text-fg-muted">{operation.result_path || '—'}</td>
                                                    <td class="text-right font-mono text-xs text-fg-muted">
                                                        {operation.max_bytes || 'default'}
                                                    </td>
                                                    <td class="w-px px-2!">
                                                        <Button
                                                            data-variant="ghost"
                                                            data-size="sm"
                                                            aria-label={`Delete ${operation.name}`}
                                                            title={`Delete ${operation.name}`}
                                                            onclick={() => void removeOperation(operation)}
                                                        >
                                                            <Trash2Icon aria-hidden="true" />
                                                        </Button>
                                                    </td>
                                                </tr>
                                            {/each}
                                        </tbody>
                                    </table>
                                </div>
                            {/if}
                        </TabsPanel>

                        <TabsPanel value="grants">
                            <div class="flex flex-wrap items-center justify-between gap-3 p-4">
                                <p class="text-xs text-fg-muted">Who may call {selected.name}, and how often.</p>
                                <Button data-size="sm" onclick={() => (grantOpen = true)}>
                                    <PlusIcon aria-hidden="true" />
                                    New grant
                                </Button>
                            </div>
                            {#if selectedGrants.length === 0}
                                <p class="border-t border-line px-4 py-8 text-center text-fg-muted">
                                    No grants yet. Only team admins can use {selected.name} until you add one.
                                </p>
                            {:else}
                                <div class="scroll-thin overflow-x-auto">
                                    <table class="data-table">
                                        <thead>
                                            <tr>
                                                <th>Applies to</th>
                                                <th>Operation</th>
                                                <th>Proxy</th>
                                                <th class="text-right">Per minute</th>
                                                <th class="text-right">Per month</th>
                                                <th><span class="sr-only">Actions</span></th>
                                            </tr>
                                        </thead>
                                        <tbody>
                                            {#each selectedGrants as grant (grant.id)}
                                                {@const subject = grantSubject(grant)}
                                                <tr>
                                                    <td>
                                                        <span class={subject.name ? 'text-fg-muted' : ''}>{subject.kind}</span>
                                                        {#if subject.name}
                                                            <span class="font-mono text-xs">{subject.name}</span>
                                                        {/if}
                                                    </td>
                                                    <td>
                                                        {#if grant.operation_id !== null}
                                                            <span class="font-mono text-xs">
                                                                {operationById.get(grant.operation_id)?.name ?? `#${grant.operation_id}`}
                                                            </span>
                                                        {:else}
                                                            <span class="text-fg-muted">Every operation</span>
                                                        {/if}
                                                    </td>
                                                    <td class="text-fg-muted">{grant.allow_proxy ? 'Allowed' : '—'}</td>
                                                    <td class="text-right font-mono text-xs text-fg-muted">
                                                        {grant.per_minute || '60'}
                                                    </td>
                                                    <td class="text-right font-mono text-xs text-fg-muted">
                                                        {grant.per_month ? grant.per_month.toLocaleString() : 'No cap'}
                                                    </td>
                                                    <td class="w-px px-2!">
                                                        <Button
                                                            data-variant="ghost"
                                                            data-size="sm"
                                                            aria-label="Delete grant"
                                                            title="Delete grant"
                                                            onclick={() => void removeGrant(grant)}
                                                        >
                                                            <Trash2Icon aria-hidden="true" />
                                                        </Button>
                                                    </td>
                                                </tr>
                                            {/each}
                                        </tbody>
                                    </table>
                                </div>
                            {/if}
                        </TabsPanel>

                        <TabsPanel value="calls">
                            <div class="flex flex-wrap items-center justify-between gap-3 p-4">
                                <p class="text-xs text-fg-muted">The latest calls through {selected.name}, newest first.</p>
                                <Button
                                    data-size="sm"
                                    disabled={requestsLoading}
                                    focusableWhenDisabled
                                    onclick={() => void loadRequests(selected.name)}
                                >
                                    <RefreshCwIcon aria-hidden="true" class={requestsLoading ? 'animate-spin' : ''} />
                                    Refresh
                                </Button>
                            </div>
                            {#if requests.length === 0}
                                <p class="border-t border-line px-4 py-8 text-center text-fg-muted">
                                    {requestsLoading ? 'Loading…' : 'No calls yet.'}
                                </p>
                            {:else}
                                <div class="scroll-thin overflow-x-auto">
                                    <table class="data-table">
                                        <thead>
                                            <tr>
                                                <th>Time</th>
                                                <th>Caller</th>
                                                <th>Operation or path</th>
                                                <th class="text-right">Status</th>
                                                <th class="text-right">Duration</th>
                                                <th class="text-right">Bytes in / out</th>
                                                <th>Error</th>
                                            </tr>
                                        </thead>
                                        <tbody>
                                            {#each requests as request (request.id)}
                                                <tr>
                                                    <td
                                                        class="font-mono text-xs text-fg-muted"
                                                        title={new Date(request.created_at).toLocaleString()}
                                                    >
                                                        {formatRelativeTime(request.created_at)}
                                                    </td>
                                                    <td class="max-w-56 truncate" title={request.caller}>
                                                        {request.caller || '—'}
                                                        {#if request.device_id !== null && deviceById.has(request.device_id)}
                                                            <span class="font-mono text-xs text-fg-muted">
                                                                {deviceById.get(request.device_id)?.uid}
                                                            </span>
                                                        {/if}
                                                    </td>
                                                    <td class="max-w-80 truncate font-mono text-xs" title={`${request.method} ${request.path}`}>
                                                        {#if request.operation_id !== null && operationById.has(request.operation_id)}
                                                            {operationById.get(request.operation_id)?.name}
                                                        {:else}
                                                            <span class="text-fg-muted">{request.method}</span> {request.path}
                                                        {/if}
                                                    </td>
                                                    <td class={['text-right font-mono text-xs', statusClass(request)]}>
                                                        {request.status || '—'}
                                                    </td>
                                                    <td class="text-right font-mono text-xs text-fg-muted">{request.duration_ms} ms</td>
                                                    <td class="text-right font-mono text-xs text-fg-muted">
                                                        {formatBytes(request.bytes_in)} / {formatBytes(request.bytes_out)}
                                                    </td>
                                                    <td class="max-w-72 truncate text-xs text-danger" title={request.error}>
                                                        {request.error}
                                                    </td>
                                                </tr>
                                            {/each}
                                        </tbody>
                                    </table>
                                </div>
                            {/if}
                        </TabsPanel>
                    </Tabs>
                </section>
            {/if}
        </div>
    {/if}
</AppShell>

<CreateConnectorDialog bind:open={createOpen} onCreated={handleCreated} />

<RotateConnectorSecretDialog bind:open={rotateOpen} connector={rotating} onRotated={handleRotated} />

<ConnectorOperationDialog
    bind:open={operationOpen}
    connector={selected}
    onCreated={(operation) => {
        liveOperations = [...liveOperations, operation].sort((a, b) => a.name.localeCompare(b.name));
        toast.success(`Created ${operation.name}`);
    }}
/>

<ConnectorGrantDialog
    bind:open={grantOpen}
    connectors={liveConnectors}
    operations={liveOperations}
    initialConnector={selectedName}
    {devices}
    {fleets}
    {tags}
    {apiTokens}
    onCreated={(grant) => {
        liveGrants = [...liveGrants, grant];
        if (grant.connector_id !== selected?.id) {
            const target = liveConnectors.find((c) => c.id === grant.connector_id);
            if (target) {
                select(target.name);
            }
        }
        toast.success('Grant created');
    }}
/>

<ConfirmDialog {confirm} />
