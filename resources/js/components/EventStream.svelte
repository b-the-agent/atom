<script lang="ts">
    import CloudIcon from '@lucide/svelte/icons/cloud';
    import PauseIcon from '@lucide/svelte/icons/pause';
    import PlayIcon from '@lucide/svelte/icons/play';
    import SearchIcon from '@lucide/svelte/icons/search';
    import Trash2Icon from '@lucide/svelte/icons/trash-2';
    import { Button } from '@ui-sdk/svelte/button';
    import { Checkbox, CheckboxIndicator } from '@ui-sdk/svelte/checkbox';
    import { Field, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input, InputClear, InputGroup } from '@ui-sdk/svelte/input';
    import { Listbox, ListboxItem } from '@ui-sdk/svelte/listbox';
    import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/svelte/tabs';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import { toast } from '@ui-sdk/svelte/toast';
    import { untrack } from 'svelte';
    import CodeBlock from '@/components/CodeBlock.svelte';
    import Tip from '@/components/Tip.svelte';
    import { publishEvent } from '@/lib/api';
    import {
        base64ByteLength,
        formatBytes,
        formatEventPayload,
        formatEventTime,
        isBinaryContentType,
        isSystemEvent,
    } from '@/lib/format';
    import type { DeviceEvent } from '@/types/deviceos';

    interface Props {
        events: DeviceEvent[];
        prefix: string;
        paused: boolean;
        defaultFleet?: string;
        showDevice?: boolean;
        listClass?: string;
        onPrefixChange: (value: string) => void;
        onTogglePause: () => void;
        onClear: () => void;
        onPublished?: (event: DeviceEvent) => void;
    }

    let {
        events,
        prefix,
        paused,
        defaultFleet = 'default',
        showDevice = true,
        listClass = 'h-[calc(100dvh-17rem)] min-h-80',
        onPrefixChange,
        onTogglePause,
        onClear,
        onPublished,
    }: Props = $props();

    let selectedKey = $state<string | null>(null);
    let pane = $state<string | null>('inspect');
    const keyOf = (ev: DeviceEvent) => `${ev.id}-${ev.published_at}`;

    // Rows from the first load stay still; only events that arrive afterwards animate in.
    let firstLoad: Set<string> | null = null;
    function arrivedLive(ev: DeviceEvent): boolean {
        if (firstLoad === null) {
            if (events.length === 0) {
                return false;
            }
            firstLoad = new Set(events.map(keyOf));
        }
        return !firstLoad.has(keyOf(ev));
    }

    // Changing the filter re-creates rows; the ones already received must not animate again.
    $effect.pre(() => {
        void prefix;
        untrack(() => {
            if (firstLoad) {
                for (const ev of events) {
                    firstLoad.add(keyOf(ev));
                }
            }
        });
    });

    let eventName = $state('');
    let eventData = $state('');
    let eventFleet = $state('');
    let eventPrivate = $state(false);
    let publishError = $state<string | null>(null);
    let publishing = $state(false);

    $effect(() => {
        if (!eventFleet && defaultFleet) {
            eventFleet = defaultFleet;
        }
    });

    const filteredEvents = $derived.by(() => {
        const needle = prefix.trim().toLowerCase();
        return needle ? events.filter((ev) => ev.name.toLowerCase().startsWith(needle)) : events;
    });

    const selected = $derived(events.find((ev) => keyOf(ev) === selectedKey) ?? null);
    const selectedPayload = $derived(selected ? formatEventPayload(selected.data, selected.content_type) : null);
    const selectedBinary = $derived(selected !== null && isBinaryContentType(selected.content_type));
    const selectedImage = $derived(
        selected !== null && (selected.content_type === 'image/png' || selected.content_type === 'image/jpeg'),
    );

    const base64PreviewLength = 512;

    function rowData(ev: DeviceEvent): string {
        if (isBinaryContentType(ev.content_type)) {
            return `${ev.content_type} · ${formatBytes(base64ByteLength(ev.data))}`;
        }
        return ev.data || '—';
    }

    const columns = $derived(
        showDevice
            ? 'grid-cols-[minmax(0,1fr)_6.5rem] @xl:grid-cols-[minmax(8rem,1.1fr)_minmax(0,1.6fr)_minmax(6rem,0.8fr)_6.5rem]'
            : 'grid-cols-[minmax(0,1fr)_6.5rem] @xl:grid-cols-[minmax(8rem,1fr)_minmax(0,1.8fr)_6.5rem]',
    );

    function selectEvent(value: string | null) {
        selectedKey = value;
        if (value) {
            pane = 'inspect';
        }
    }

    function fullTimestamp(iso: string): string {
        const date = new Date(iso);
        return Number.isNaN(date.getTime())
            ? iso
            : `${date.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' })} ${formatEventTime(iso)}`;
    }

    async function publish(e: SubmitEvent) {
        e.preventDefault();
        const name = eventName.trim();
        if (!name) {
            publishError = 'Give the event a name, such as sensor/temp.';
            return;
        }

        publishError = null;
        publishing = true;
        try {
            const result = await publishEvent({
                name,
                data: eventData,
                fleet: eventFleet.trim() || undefined,
                private: eventPrivate,
            });
            if (result.event) {
                onPublished?.(result.event);
                selectedKey = keyOf(result.event);
                pane = 'inspect';
            }
            eventName = '';
            eventData = '';
            toast.success(`Published ${name}`);
        } catch (err) {
            publishError = err instanceof Error ? err.message : 'The event could not be published.';
        } finally {
            publishing = false;
        }
    }
</script>

<div class="@container">
<div class="panel grid overflow-hidden @3xl:grid-cols-[minmax(0,1fr)_22rem]">
    <div class="min-w-0">
        <div class="flex items-center gap-2 border-b border-line p-2">
            <Tip label={paused ? 'Resume stream' : 'Pause stream'}>
                {#snippet trigger(props)}
                    <Button {...props} aria-label={paused ? 'Resume stream' : 'Pause stream'} onclick={onTogglePause}>
                        {#if paused}
                            <PlayIcon aria-hidden="true" />
                        {:else}
                            <PauseIcon aria-hidden="true" />
                        {/if}
                    </Button>
                {/snippet}
            </Tip>
            <Tip label="Clear events">
                {#snippet trigger(props)}
                    <Button {...props} aria-label="Clear events" onclick={onClear}>
                        <Trash2Icon aria-hidden="true" />
                    </Button>
                {/snippet}
            </Tip>
            <InputGroup class="min-w-0 flex-1 items-center gap-2 ps-2.5">
                <SearchIcon size={14} aria-hidden="true" />
                <Input
                    type="search"
                    aria-label="Filter events by name prefix"
                    placeholder="Filter by name prefix, such as sensor/"
                    value={prefix}
                    oninput={(e) => onPrefixChange(e.currentTarget.value)}
                    class="font-mono placeholder:font-sans"
                />
                <InputClear aria-label="Clear filter" />
            </InputGroup>
            <span class="hidden shrink-0 px-1 text-xs text-fg-subtle tabular-nums sm:block">
                {filteredEvents.length}
                {filteredEvents.length === 1 ? 'event' : 'events'}
                {#if paused}· paused{/if}
            </span>
        </div>

        <div
            aria-hidden="true"
            class={['grid h-9 items-center gap-4 border-b border-line bg-raised px-3 text-xs font-medium text-fg-muted', columns]}
        >
            <span>Name</span>
            <span class="hidden @xl:block">Data</span>
            {#if showDevice}
                <span class="hidden @xl:block">Device</span>
            {/if}
            <span class="text-end">Published</span>
        </div>

        <div class={['scroll-thin overflow-y-auto', listClass]}>
            {#if filteredEvents.length === 0}
                <div class="flex h-full flex-col items-center justify-center px-6 text-center">
                    {#if prefix}
                        <p class="text-fg">No events start with <code class="text-fg">{prefix}</code></p>
                        <p class="mt-1 text-fg-muted">Clear the filter to see the whole stream.</p>
                    {:else}
                        <p class="text-fg">Waiting for events</p>
                        <p class="mt-1 max-w-sm text-fg-muted">
                            Events show up here the moment a device publishes them. Send one yourself from the
                            Publish tab.
                        </p>
                    {/if}
                </div>
            {:else}
                <Listbox aria-label="Events" value={selectedKey} onValueChange={(value) => selectEvent(value as string | null)}>
                    {#each filteredEvents as ev (keyOf(ev))}
                        <ListboxItem
                            value={keyOf(ev)}
                            class={`grid h-10 cursor-default items-center gap-4 rounded-none border-b border-line px-3 text-sm data-highlighted:bg-raised data-selected:bg-hover ${columns}`}
                            style={arrivedLive(ev) ? 'animation: row-arrive 900ms var(--ease-out)' : undefined}
                        >
                            {#if isSystemEvent(ev.name)}
                                <span class="flex min-w-0 items-center gap-1.5 font-mono text-fg-muted" title="Published by Atom">
                                    <CloudIcon size={12} class="shrink-0 text-fg-subtle" aria-label="System event" />
                                    <span class="truncate">{ev.name}</span>
                                </span>
                            {:else}
                                <span class="truncate font-mono text-fg">{ev.name}</span>
                            {/if}
                            <span
                                class={[
                                    'hidden truncate font-mono text-xs @xl:block',
                                    isBinaryContentType(ev.content_type) ? 'text-fg-subtle' : 'text-fg-muted',
                                ]}
                            >
                                {rowData(ev)}
                            </span>
                            {#if showDevice}
                                <span class="hidden truncate text-fg-muted @xl:block">{ev.source_name || 'API'}</span>
                            {/if}
                            <span class="text-end font-mono text-xs text-fg-subtle tabular-nums">
                                {formatEventTime(ev.published_at)}
                            </span>
                        </ListboxItem>
                    {/each}
                </Listbox>
            {/if}
        </div>
    </div>

    <Tabs bind:value={pane} class="min-w-0 border-t border-line @3xl:border-s @3xl:border-t-0">
        <TabsList aria-label="Event tools" class="px-3">
            <TabsTab value="inspect">Inspect</TabsTab>
            <TabsTab value="publish">Publish</TabsTab>
        </TabsList>

        <TabsPanel value="inspect" class="p-3">
            {#if selected && selectedPayload}
                <p class="font-mono text-base break-all text-fg">{selected.name}</p>
                {#if isSystemEvent(selected.name)}
                    <p class="mt-1 flex items-center gap-1.5 text-xs text-fg-muted">
                        <CloudIcon size={12} aria-hidden="true" />
                        System event, published by Atom
                    </p>
                {/if}
                <dl class="mt-3 grid grid-cols-[5.5rem_minmax(0,1fr)] gap-y-1.5 text-sm">
                    <dt class="text-fg-muted">Published</dt>
                    <dd class="font-mono text-xs leading-5 tabular-nums">{fullTimestamp(selected.published_at)}</dd>
                    <dt class="text-fg-muted">Device</dt>
                    <dd class="truncate">{selected.source_name || 'API'}</dd>
                    <dt class="text-fg-muted">Fleet</dt>
                    <dd class="truncate">{selected.fleet || 'default'}</dd>
                    <dt class="text-fg-muted">Type</dt>
                    <dd class="truncate font-mono text-xs leading-5">{selected.content_type || 'text/plain'}</dd>
                    {#if selectedBinary}
                        <dt class="text-fg-muted">Size</dt>
                        <dd class="font-mono text-xs leading-5 tabular-nums">
                            {formatBytes(base64ByteLength(selected.data))}
                        </dd>
                    {/if}
                    <dt class="text-fg-muted">Visibility</dt>
                    <dd>{selected.private ? 'Private' : 'Public'}</dd>
                    {#if selected.ttl_seconds > 0}
                        <dt class="text-fg-muted">TTL</dt>
                        <dd class="tabular-nums">{selected.ttl_seconds}s</dd>
                    {/if}
                </dl>
                {#if selectedImage}
                    <p class="mt-4 mb-1.5 text-xs font-medium text-fg-muted">Image</p>
                    <div class="flex justify-center rounded-md border border-line bg-chrome p-3">
                        <img
                            src={`data:${selected.content_type};base64,${selected.data}`}
                            alt={`Image data of ${selected.name}`}
                            class="max-h-60 max-w-full object-contain"
                        />
                    </div>
                {/if}
                {#if selectedBinary}
                    <p class="mt-4 mb-1.5 text-xs font-medium text-fg-muted">
                        Base64{selected.data.length > base64PreviewLength ? ', first 512 characters' : ''}
                    </p>
                    <CodeBlock
                        code={selected.data.slice(0, base64PreviewLength)}
                        label="Copy preview"
                        class="max-h-40 [&_pre]:break-all [&_pre]:whitespace-pre-wrap"
                    />
                {:else}
                    <p class="mt-4 mb-1.5 text-xs font-medium text-fg-muted">
                        {selectedPayload.isJson ? 'Data (JSON)' : 'Data'}
                    </p>
                    <CodeBlock code={selectedPayload.text} label="Copy data" class="max-h-80" />
                {/if}
            {:else}
                <p class="py-10 text-center text-fg-muted">Select an event to read its payload.</p>
            {/if}
        </TabsPanel>

        <TabsPanel value="publish" class="p-3">
            <form onsubmit={publish} class="flex flex-col gap-3">
                <Field>
                    <FieldLabel>Event name</FieldLabel>
                    <Input bind:value={eventName} placeholder="sensor/temp" class="font-mono" required />
                </Field>
                <Field>
                    <FieldLabel>Fleet</FieldLabel>
                    <Input bind:value={eventFleet} placeholder="default" class="font-mono" />
                </Field>
                <Field>
                    <FieldLabel>Data</FieldLabel>
                    <Textarea
                        bind:value={eventData}
                        rows={4}
                        placeholder={'{"celsius": 21.4}'}
                        class="font-mono text-xs"
                    />
                </Field>
                <label>
                    <Checkbox bind:checked={eventPrivate}><CheckboxIndicator /></Checkbox>
                    Private to this account
                </label>
                {#if publishError}
                    <p role="alert" class="text-xs text-danger">{publishError}</p>
                {/if}
                <Button type="submit" data-variant="solid" disabled={publishing} focusableWhenDisabled>
                    {publishing ? 'Publishing…' : 'Publish event'}
                </Button>
            </form>
        </TabsPanel>
    </Tabs>
</div>
</div>
