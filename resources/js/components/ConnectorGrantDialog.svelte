<script lang="ts" module>
    export type GrantSubject = 'all' | 'fleet' | 'tag' | 'device' | 'api_token';

    export const subjectLabel: Record<GrantSubject, string> = {
        all: 'All devices',
        fleet: 'Fleet',
        tag: 'Device tag',
        device: 'Device',
        api_token: 'API token',
    };
</script>

<script lang="ts">
    import XIcon from '@lucide/svelte/icons/x';
    import { Button } from '@ui-sdk/svelte/button';
    import {
        Dialog,
        DialogBackdrop,
        DialogClose,
        DialogContent,
        DialogDescription,
        DialogTitle,
    } from '@ui-sdk/svelte/dialog';
    import { Field, FieldDescription, FieldError, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { Switch, SwitchThumb } from '@ui-sdk/svelte/switch';
    import { ConnectorApiError, createConnectorGrant, failureMessage } from '@/lib/connectors';
    import type {
        Connector,
        ConnectorGrant,
        ConnectorGrantDevice,
        ConnectorGrantToken,
        ConnectorOperation,
        CreateConnectorGrantInput,
    } from '@/types/atom';

    interface Props {
        open: boolean;
        connectors: Connector[];
        operations: ConnectorOperation[];
        initialConnector: string | null;
        devices: ConnectorGrantDevice[];
        fleets: string[];
        tags: string[];
        apiTokens: ConnectorGrantToken[];
        onCreated: (grant: ConnectorGrant) => void;
    }

    let {
        open = $bindable(),
        connectors,
        operations,
        initialConnector,
        devices,
        fleets,
        tags,
        apiTokens,
        onCreated,
    }: Props = $props();

    const everyOperation = '__all__';
    const shownFields = ['connector', 'operation', 'fleet', 'tag', 'device', 'api_token', 'allow_proxy', 'per_minute', 'per_month'];

    const subjectItems = (Object.keys(subjectLabel) as GrantSubject[]).map((value) => ({ value, label: subjectLabel[value] }));

    let connector = $state<string | null>(null);
    let operation = $state<string | null>(everyOperation);
    let subject = $state<string | null>('all');
    let target = $state<string | null>(null);
    let tag = $state('');
    let allowProxy = $state(false);
    let perMinute = $state('');
    let perMonth = $state('');
    let submitting = $state(false);
    let errors = $state<Record<string, string>>({});
    let error = $state<string | null>(null);

    $effect(() => {
        if (open && connector === null) {
            connector = initialConnector ?? connectors[0]?.name ?? null;
        }
    });

    const connectorItems = $derived(connectors.map((c) => ({ value: c.name, label: c.name })));
    const selectedConnector = $derived(connectors.find((c) => c.name === connector) ?? null);
    const operationItems = $derived([
        { value: everyOperation, label: 'Every operation' },
        ...operations
            .filter((o) => o.connector_id === selectedConnector?.id)
            .map((o) => ({ value: o.name, label: o.name })),
    ]);
    const wholeConnector = $derived(operation === everyOperation || operation === null);

    const targetItems = $derived.by(() => {
        switch (subject) {
            case 'fleet':
                return fleets.map((f) => ({ value: f, label: f }));
            case 'device':
                return devices.map((d) => ({ value: String(d.id), label: `${d.name} · ${d.uid}` }));
            case 'api_token':
                return apiTokens.map((t) => ({ value: String(t.id), label: `${t.name} · ${t.scope}` }));
            default:
                return [];
        }
    });

    function reset() {
        connector = null;
        operation = everyOperation;
        subject = 'all';
        target = null;
        tag = '';
        allowProxy = false;
        perMinute = '';
        perMonth = '';
        errors = {};
        error = null;
    }

    function clear(field: string) {
        if (errors[field]) {
            const { [field]: _, ...rest } = errors;
            errors = rest;
        }
    }

    function subjectField(): string {
        return subject === 'all' ? 'fleet' : (subject ?? 'fleet');
    }

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        if (!connector) {
            return;
        }
        const input: CreateConnectorGrantInput = {
            connector,
            allow_proxy: wholeConnector && allowProxy,
            per_minute: perMinute.trim() === '' ? 0 : Number(perMinute),
            per_month: perMonth.trim() === '' ? 0 : Number(perMonth),
        };
        if (!wholeConnector && operation) {
            input.operation = operation;
        }
        if (subject === 'fleet' && target) {
            input.fleet = target;
        } else if (subject === 'tag') {
            input.tag = tag.trim();
        } else if (subject === 'device' && target) {
            input.device = Number(target);
        } else if (subject === 'api_token' && target) {
            input.api_token = Number(target);
        }
        if (subject !== 'all' && subject !== 'tag' && !target) {
            errors = { [subjectField()]: `Choose a ${subjectLabel[subject as GrantSubject].toLowerCase()}.` };
            return;
        }

        submitting = true;
        errors = {};
        error = null;
        try {
            onCreated(await createConnectorGrant(input));
            open = false;
        } catch (err) {
            if (err instanceof ConnectorApiError && Object.keys(err.fields).length > 0) {
                errors = err.fields;
                const other = Object.entries(err.fields).find(([field]) => !shownFields.includes(field));
                error = other ? other[1] : null;
            } else {
                error = failureMessage(err, 'The grant could not be created.');
            }
        } finally {
            submitting = false;
        }
    }

    const subjectError = $derived(errors[subjectField()] ?? null);
</script>

<Dialog bind:open onOpenChangeComplete={(isOpen) => !isOpen && reset()}>
    <DialogBackdrop />
    <DialogContent class="w-[min(32rem,calc(100vw-2rem))]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>New grant</DialogTitle>
                <DialogDescription>Let devices or an app use a connector, within limits. Admins need no grant.</DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>

        <form onsubmit={submit} class="flex flex-col gap-4">
            <div class="grid gap-4 sm:grid-cols-2">
                <Field invalid={errors.connector ? true : undefined}>
                    <FieldLabel>Connector</FieldLabel>
                    <Select
                        bind:value={connector}
                        items={connectorItems}
                        onValueChange={() => {
                            operation = everyOperation;
                            clear('connector');
                        }}
                    >
                        <SelectTrigger class="justify-between font-mono">
                            <SelectValue class="truncate" placeholder="Choose a connector" />
                        </SelectTrigger>
                        <SelectContent>
                            {#each connectorItems as item (item.value)}
                                <SelectItem value={item.value} class="font-mono">{item.label}</SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                    {#if errors.connector}
                        <FieldError match>{errors.connector}</FieldError>
                    {/if}
                </Field>
                <Field invalid={errors.operation ? true : undefined}>
                    <FieldLabel>Operation</FieldLabel>
                    <Select bind:value={operation} items={operationItems} onValueChange={() => clear('operation')}>
                        <SelectTrigger class={['justify-between', !wholeConnector && 'font-mono']}>
                            <SelectValue class="truncate" />
                        </SelectTrigger>
                        <SelectContent>
                            {#each operationItems as item (item.value)}
                                <SelectItem value={item.value} class={item.value === everyOperation ? '' : 'font-mono'}>
                                    {item.label}
                                </SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                    {#if errors.operation}
                        <FieldError match>{errors.operation}</FieldError>
                    {/if}
                </Field>
            </div>

            <div class={['grid gap-4', subject !== 'all' && 'sm:grid-cols-2']}>
                <Field>
                    <FieldLabel>Applies to</FieldLabel>
                    <Select
                        bind:value={subject}
                        items={subjectItems}
                        onValueChange={() => {
                            target = null;
                            errors = {};
                        }}
                    >
                        <SelectTrigger class="justify-between">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            {#each subjectItems as item (item.value)}
                                <SelectItem value={item.value}>{item.label}</SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                </Field>
                {#if subject === 'tag'}
                    <Field invalid={subjectError ? true : undefined}>
                        <FieldLabel>Tag</FieldLabel>
                        <Input
                            bind:value={tag}
                            placeholder={tags[0] ?? 'outdoor'}
                            class="font-mono"
                            required
                            autocomplete="off"
                            onValueChange={() => (errors = {})}
                        />
                        {#if subjectError}
                            <FieldError match>{subjectError}</FieldError>
                        {:else if tags.length > 0}
                            <FieldDescription>In use: <span class="font-mono">{tags.join(', ')}</span></FieldDescription>
                        {/if}
                    </Field>
                {:else if subject !== 'all'}
                    <Field invalid={subjectError ? true : undefined}>
                        <FieldLabel>{subjectLabel[subject as GrantSubject]}</FieldLabel>
                        <Select bind:value={target} items={targetItems} onValueChange={() => (errors = {})}>
                            <SelectTrigger class="justify-between font-mono" disabled={targetItems.length === 0}>
                                <SelectValue class="truncate" placeholder={targetItems.length === 0 ? 'None yet' : 'Choose one'} />
                            </SelectTrigger>
                            <SelectContent>
                                {#each targetItems as item (item.value)}
                                    <SelectItem value={item.value} class="font-mono">{item.label}</SelectItem>
                                {/each}
                            </SelectContent>
                        </Select>
                        {#if subjectError}
                            <FieldError match>{subjectError}</FieldError>
                        {/if}
                    </Field>
                {/if}
            </div>

            <div class="grid gap-4 sm:grid-cols-2">
                <Field invalid={errors.per_minute ? true : undefined}>
                    <FieldLabel>Per minute</FieldLabel>
                    <Input
                        bind:value={perMinute}
                        type="number"
                        inputmode="numeric"
                        min={0}
                        max={6000}
                        placeholder="60"
                        class="font-mono"
                        onValueChange={() => clear('per_minute')}
                    />
                    {#if errors.per_minute}
                        <FieldError match>{errors.per_minute}</FieldError>
                    {:else}
                        <FieldDescription>Empty uses the default of 60.</FieldDescription>
                    {/if}
                </Field>
                <Field invalid={errors.per_month ? true : undefined}>
                    <FieldLabel>Per month</FieldLabel>
                    <Input
                        bind:value={perMonth}
                        type="number"
                        inputmode="numeric"
                        min={0}
                        placeholder="No cap"
                        class="font-mono"
                        onValueChange={() => clear('per_month')}
                    />
                    {#if errors.per_month}
                        <FieldError match>{errors.per_month}</FieldError>
                    {:else}
                        <FieldDescription>Calls in a calendar month.</FieldDescription>
                    {/if}
                </Field>
            </div>

            <Field invalid={errors.allow_proxy ? true : undefined} disabled={!wholeConnector}>
                <div class="flex items-center justify-between gap-4">
                    <div>
                        <FieldLabel>Allow the raw proxy</FieldLabel>
                        <FieldDescription>
                            {wholeConnector
                                ? 'Also lets callers send any request to the base URL with the credential added.'
                                : 'The proxy needs a grant for every operation.'}
                        </FieldDescription>
                    </div>
                    <Switch bind:checked={allowProxy} onCheckedChange={() => clear('allow_proxy')}>
                        <SwitchThumb />
                    </Switch>
                </div>
                {#if errors.allow_proxy}
                    <FieldError match>{errors.allow_proxy}</FieldError>
                {/if}
            </Field>

            {#if error}
                <p role="alert" class="text-xs text-danger">{error}</p>
            {/if}

            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button type="submit" data-variant="solid" disabled={submitting || !connector} focusableWhenDisabled>
                    {submitting ? 'Creating…' : 'Create grant'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
