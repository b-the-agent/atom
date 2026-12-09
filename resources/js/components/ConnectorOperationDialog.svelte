<script lang="ts">
    import PlusIcon from '@lucide/svelte/icons/plus';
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
    import {
        SegmentedControl,
        SegmentedControlIndicator,
        SegmentedControlItem,
    } from '@ui-sdk/svelte/segmented-control';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import { ConnectorApiError, createConnectorOperation, failureMessage } from '@/lib/connectors';
    import type { Connector, ConnectorMethod, ConnectorOperation } from '@/types/atom';

    interface Props {
        open: boolean;
        connector: Connector | null;
        onCreated: (operation: ConnectorOperation) => void;
    }

    let { open = $bindable(), connector, onCreated }: Props = $props();

    const methods: ConnectorMethod[] = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'];
    const shownFields = ['name', 'description', 'method', 'path', 'query', 'body', 'result_path', 'max_bytes'];

    type QueryRow = { key: string; value: string };

    let name = $state('');
    let description = $state('');
    let method = $state<string | null>('POST');
    let path = $state('/');
    let queryMode = $state<'rows' | 'json'>('rows');
    let queryRows = $state<QueryRow[]>([]);
    let queryJson = $state('{}');
    let body = $state('');
    let resultPath = $state('');
    let maxBytes = $state('');
    let submitting = $state(false);
    let errors = $state<Record<string, string>>({});
    let error = $state<string | null>(null);

    const queryCheck = $derived.by((): { query: Record<string, string> | null; error: string | null } => {
        if (queryMode === 'rows') {
            const query: Record<string, string> = {};
            for (const row of queryRows) {
                if (row.key.trim()) {
                    query[row.key.trim()] = row.value;
                }
            }
            return { query, error: null };
        }
        let parsed: unknown;
        try {
            parsed = JSON.parse(queryJson.trim() || '{}');
        } catch {
            return { query: null, error: 'Not valid JSON.' };
        }
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
            return { query: null, error: 'The query is a JSON object, such as {"q": "{{term}}"}.' };
        }
        if (Object.values(parsed).some((v) => typeof v !== 'string')) {
            return { query: null, error: 'Every query value is a string.' };
        }
        return { query: parsed as Record<string, string>, error: null };
    });

    const bodyError = $derived.by(() => {
        if (!body.trim()) {
            return null;
        }
        try {
            JSON.parse(body);
            return null;
        } catch {
            return 'Not valid JSON.';
        }
    });

    function switchQueryMode(next: 'rows' | 'json') {
        if (next === queryMode) {
            return;
        }
        if (next === 'json') {
            queryJson = JSON.stringify(queryCheck.query ?? {}, null, 2);
        } else if (queryCheck.query) {
            queryRows = Object.entries(queryCheck.query).map(([key, value]) => ({ key, value }));
        }
        queryMode = next;
    }

    function reset() {
        name = '';
        description = '';
        method = 'POST';
        path = '/';
        queryMode = 'rows';
        queryRows = [];
        queryJson = '{}';
        body = '';
        resultPath = '';
        maxBytes = '';
        errors = {};
        error = null;
    }

    function clear(field: string) {
        if (errors[field]) {
            const { [field]: _, ...rest } = errors;
            errors = rest;
        }
    }

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        if (!connector || !queryCheck.query || bodyError) {
            return;
        }
        submitting = true;
        errors = {};
        error = null;
        try {
            const operation = await createConnectorOperation({
                connector: connector.name,
                name: name.trim(),
                description: description.trim(),
                method: (method ?? 'GET') as ConnectorMethod,
                path: path.trim(),
                query: queryCheck.query,
                body: body.trim(),
                result_path: resultPath.trim(),
                max_bytes: maxBytes.trim() === '' ? 0 : Number(maxBytes),
            });
            onCreated(operation);
            open = false;
        } catch (err) {
            if (err instanceof ConnectorApiError && Object.keys(err.fields).length > 0) {
                errors = err.fields;
                const other = Object.entries(err.fields).find(([field]) => !shownFields.includes(field));
                error = other ? other[1] : null;
            } else {
                error = failureMessage(err, 'The operation could not be created.');
            }
        } finally {
            submitting = false;
        }
    }
</script>

<Dialog bind:open onOpenChangeComplete={(isOpen) => !isOpen && reset()}>
    <DialogBackdrop />
    <DialogContent class="max-h-[calc(100dvh-2rem)] w-[min(38rem,calc(100vw-2rem))] grid-rows-[auto_minmax(0,1fr)]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>New operation</DialogTitle>
                <DialogDescription>
                    A named call on <span class="font-mono">{connector?.name}</span> that devices invoke with a few
                    arguments. Path, query values and body take <span class="font-mono">{'{{argument}}'}</span> placeholders.
                </DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>

        <form onsubmit={submit} class="scroll-thin -mx-1 flex min-h-0 flex-col gap-4 overflow-y-auto px-1">
            <div class="grid gap-4 sm:grid-cols-2">
                <Field invalid={errors.name ? true : undefined}>
                    <FieldLabel>Name</FieldLabel>
                    <Input
                        bind:value={name}
                        placeholder="web.scrape"
                        class="font-mono"
                        required
                        maxlength={64}
                        autocomplete="off"
                        onValueChange={() => clear('name')}
                    />
                    {#if errors.name}
                        <FieldError match>{errors.name}</FieldError>
                    {:else}
                        <FieldDescription>Lowercase letters, digits, dots, dashes and underscores.</FieldDescription>
                    {/if}
                </Field>
                <Field invalid={errors.description ? true : undefined}>
                    <FieldLabel>Description</FieldLabel>
                    <Input
                        bind:value={description}
                        placeholder="Fetch a page as Markdown"
                        maxlength={500}
                        onValueChange={() => clear('description')}
                    />
                    {#if errors.description}
                        <FieldError match>{errors.description}</FieldError>
                    {/if}
                </Field>
            </div>

            <div class="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
                <Field invalid={errors.method ? true : undefined}>
                    <FieldLabel>Method</FieldLabel>
                    <Select bind:value={method} items={methods}>
                        <SelectTrigger class="justify-between font-mono">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            {#each methods as item (item)}
                                <SelectItem value={item} class="font-mono">{item}</SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                    {#if errors.method}
                        <FieldError match>{errors.method}</FieldError>
                    {/if}
                </Field>
                <Field invalid={errors.path ? true : undefined}>
                    <FieldLabel>Path</FieldLabel>
                    <Input
                        bind:value={path}
                        placeholder="/v1/scrape"
                        class="font-mono"
                        required
                        maxlength={2000}
                        autocomplete="off"
                        spellcheck={false}
                        onValueChange={() => clear('path')}
                    />
                    {#if errors.path}
                        <FieldError match>{errors.path}</FieldError>
                    {:else}
                        <FieldDescription>Added to <span class="font-mono">{connector?.base_url}</span>.</FieldDescription>
                    {/if}
                </Field>
            </div>

            <div class="flex flex-col gap-2">
                <div class="flex items-center justify-between gap-3">
                    <span id="operation-query-label" class="text-sm font-medium">Query</span>
                    <SegmentedControl
                        value={queryMode}
                        onValueChange={(value) => switchQueryMode(value as 'rows' | 'json')}
                        aria-label="Query format"
                        data-size="sm"
                    >
                        <SegmentedControlIndicator />
                        <SegmentedControlItem value="rows">Rows</SegmentedControlItem>
                        <SegmentedControlItem value="json" disabled={queryMode === 'rows' && !queryCheck.query}>JSON</SegmentedControlItem>
                    </SegmentedControl>
                </div>
                {#if queryMode === 'rows'}
                    {#each queryRows as row, index (index)}
                        <div class="flex gap-2">
                            <Input
                                bind:value={row.key}
                                aria-label={`Query parameter ${index + 1} name`}
                                placeholder="name"
                                class="min-w-0 flex-1 font-mono"
                                autocomplete="off"
                            />
                            <Input
                                bind:value={row.value}
                                aria-label={`Query parameter ${index + 1} value`}
                                placeholder={'{{argument}}'}
                                class="min-w-0 flex-[1.5] font-mono"
                                autocomplete="off"
                            />
                            <Button
                                data-variant="ghost"
                                aria-label={`Remove query parameter ${index + 1}`}
                                onclick={() => (queryRows = queryRows.filter((_, i) => i !== index))}
                            >
                                <XIcon aria-hidden="true" />
                            </Button>
                        </div>
                    {/each}
                    <Button
                        data-size="sm"
                        class="w-fit"
                        onclick={() => (queryRows = [...queryRows, { key: '', value: '' }])}
                    >
                        <PlusIcon aria-hidden="true" />
                        Add parameter
                    </Button>
                {:else}
                    <Field invalid={queryCheck.error ? true : undefined}>
                        <Textarea
                            bind:value={queryJson}
                            rows={3}
                            spellcheck={false}
                            aria-labelledby="operation-query-label"
                            class="font-mono text-xs leading-relaxed"
                        />
                        {#if queryCheck.error}
                            <FieldError match>{queryCheck.error}</FieldError>
                        {/if}
                    </Field>
                {/if}
                {#if errors.query}
                    <p role="alert" class="text-xs text-danger">{errors.query}</p>
                {/if}
            </div>

            <Field invalid={bodyError || errors.body ? true : undefined}>
                <FieldLabel>Body</FieldLabel>
                <Textarea
                    bind:value={body}
                    rows={4}
                    spellcheck={false}
                    placeholder={'{"url": "{{url}}", "formats": ["markdown"]}'}
                    class="font-mono text-xs leading-relaxed"
                    onValueChange={() => clear('body')}
                />
                {#if bodyError || errors.body}
                    <FieldError match>{bodyError ?? errors.body}</FieldError>
                {:else}
                    <FieldDescription>
                        A JSON template. A string that is only a placeholder becomes the argument's JSON value.
                    </FieldDescription>
                {/if}
            </Field>

            <div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_9rem]">
                <Field invalid={errors.result_path ? true : undefined}>
                    <FieldLabel>Result path</FieldLabel>
                    <Input
                        bind:value={resultPath}
                        placeholder="data.markdown"
                        class="font-mono"
                        maxlength={200}
                        autocomplete="off"
                        onValueChange={() => clear('result_path')}
                    />
                    {#if errors.result_path}
                        <FieldError match>{errors.result_path}</FieldError>
                    {:else}
                        <FieldDescription>The part of a JSON answer to send back. Empty sends all of it.</FieldDescription>
                    {/if}
                </Field>
                <Field invalid={errors.max_bytes ? true : undefined}>
                    <FieldLabel>Max bytes</FieldLabel>
                    <Input
                        bind:value={maxBytes}
                        type="number"
                        inputmode="numeric"
                        min={0}
                        max={16384}
                        placeholder="1024"
                        class="font-mono"
                        onValueChange={() => clear('max_bytes')}
                    />
                    {#if errors.max_bytes}
                        <FieldError match>{errors.max_bytes}</FieldError>
                    {:else}
                        <FieldDescription>Up to 16384.</FieldDescription>
                    {/if}
                </Field>
            </div>

            {#if error}
                <p role="alert" class="text-xs text-danger">{error}</p>
            {/if}

            <div class="sticky bottom-0 flex justify-end gap-2 bg-raised pt-1">
                <DialogClose>Cancel</DialogClose>
                <Button
                    type="submit"
                    data-variant="solid"
                    disabled={submitting || Boolean(bodyError) || !queryCheck.query}
                    focusableWhenDisabled
                >
                    {submitting ? 'Creating…' : 'Create operation'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
