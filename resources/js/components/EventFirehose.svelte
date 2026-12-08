<script lang="ts">
    import { publishEvent } from '@/lib/api';
    import { formatEventPayload, formatEventTime } from '@/lib/format';
    import type { ConnectionState, DeviceEvent } from '@/types/deviceos';

    type Props = {
        events: DeviceEvent[];
        apiToken: string;
        connectionState: ConnectionState;
        prefix: string;
        paused: boolean;
        title?: string;
        subtitle?: string;
        defaultFleet?: string;
        showPublishForm?: boolean;
        maxHeightClass?: string;
        onPrefixChange: (value: string) => void;
        onTogglePause: () => void;
        onClear: () => void;
        onPublished?: (event: DeviceEvent) => void;
    };

    let {
        events,
        apiToken,
        connectionState,
        prefix,
        paused,
        title = 'Global Event Bus',
        subtitle = 'Live telemetry firehose',
        defaultFleet = 'default',
        showPublishForm = true,
        maxHeightClass = 'h-[460px]',
        onPrefixChange,
        onTogglePause,
        onClear,
        onPublished,
    }: Props = $props();

    let publishOpen = $state(false);
    let eventName = $state('');
    let eventData = $state('');
    let eventFleet = $state('');
    let eventPrivate = $state(false);
    let publishing = $state(false);
    let publishError = $state<string | null>(null);
    let publishSuccess = $state<string | null>(null);

    $effect(() => {
        if (!eventFleet && defaultFleet) {
            eventFleet = defaultFleet;
        }
    });

    const filteredEvents = $derived.by(() => {
        const needle = prefix.trim().toLowerCase();
        if (!needle) {
            return events;
        }
        return events.filter((ev) => ev.name.toLowerCase().startsWith(needle));
    });

    async function handlePublish(e: SubmitEvent) {
        e.preventDefault();
        const trimmedName = eventName.trim();
        if (!trimmedName) {
            publishError = 'Event name is required.';
            return;
        }

        publishing = true;
        publishError = null;
        publishSuccess = null;

        try {
            const result = await publishEvent(apiToken, {
                name: trimmedName,
                data: eventData,
                fleet: eventFleet.trim() || undefined,
                private: eventPrivate,
            });
            if (result.event) {
                onPublished?.(result.event);
            }
            eventName = '';
            eventData = '';
            publishSuccess = `Published "${trimmedName}"`;
            setTimeout(() => {
                publishSuccess = null;
            }, 2500);
        } catch (err) {
            publishError = err instanceof Error ? err.message : 'Failed to publish event';
        } finally {
            publishing = false;
        }
    }
</script>

<section class="flex flex-col rounded-xl border border-zinc-800 bg-zinc-900/70 overflow-hidden">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800 px-4 py-3 bg-zinc-900/90">
        <div>
            <div class="flex items-center gap-2">
                <h2 class="text-sm font-semibold tracking-tight text-zinc-100">{title}</h2>
                <span class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
                    {filteredEvents.length}
                </span>
                {#if paused}
                    <span class="rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 font-mono text-[10px] uppercase text-amber-300">
                        Paused
                    </span>
                {:else if connectionState === 'connected'}
                    <span class="rounded border border-emerald-500/30 bg-emerald-500/10 px-1.5 py-0.5 font-mono text-[10px] uppercase text-emerald-300">
                        Streaming
                    </span>
                {/if}
            </div>
            <p class="mt-0.5 text-xs text-zinc-500">{subtitle}</p>
        </div>

        <div class="flex items-center gap-1.5">
            {#if showPublishForm}
                <button
                    type="button"
                    onclick={() => (publishOpen = !publishOpen)}
                    class={`rounded-md border px-2.5 py-1 text-xs font-medium transition cursor-pointer ${
                        publishOpen
                            ? 'border-cyan-500/40 bg-cyan-500/15 text-cyan-300'
                            : 'border-zinc-700 bg-zinc-800/80 text-zinc-200 hover:border-zinc-600 hover:bg-zinc-800'
                    }`}
                >
                    {publishOpen ? 'Close Publish' : '+ Publish'}
                </button>
            {/if}
            <button
                type="button"
                onclick={onTogglePause}
                class={`rounded-md border px-2.5 py-1 text-xs font-medium transition cursor-pointer ${
                    paused
                        ? 'border-amber-500/40 bg-amber-500/15 text-amber-300 hover:bg-amber-500/20'
                        : 'border-zinc-700 bg-zinc-800/80 text-zinc-300 hover:border-zinc-600 hover:text-zinc-100'
                }`}
            >
                {paused ? 'Resume' : 'Pause'}
            </button>
            <button
                type="button"
                onclick={onClear}
                class="rounded-md border border-zinc-700 bg-zinc-800/80 px-2.5 py-1 text-xs font-medium text-zinc-400 transition hover:border-zinc-600 hover:text-zinc-200 cursor-pointer"
            >
                Clear
            </button>
        </div>
    </div>

    <div class="border-b border-zinc-800/80 bg-zinc-950/50 px-4 py-2.5">
        <div class="relative flex items-center">
            <span class="pointer-events-none absolute left-2.5 font-mono text-xs text-zinc-500">prefix:</span>
            <input
                type="text"
                value={prefix}
                oninput={(e) => onPrefixChange((e.currentTarget as HTMLInputElement).value)}
                placeholder="all events (e.g. sensor/ or temp)"
                aria-label="Event prefix filter"
                class="w-full rounded-md border border-zinc-800 bg-zinc-950 py-1.5 pl-16 pr-8 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
            />
            {#if prefix}
                <button
                    type="button"
                    onclick={() => onPrefixChange('')}
                    aria-label="Clear prefix filter"
                    class="absolute right-2 text-xs text-zinc-500 hover:text-zinc-300 cursor-pointer"
                >
                    ×
                </button>
            {/if}
        </div>
    </div>

    {#if showPublishForm && publishOpen}
        <form onsubmit={handlePublish} class="border-b border-zinc-800 bg-zinc-950/80 px-4 py-3 space-y-2.5">
            <div class="flex items-center justify-between">
                <span class="font-mono text-[11px] uppercase tracking-wider text-cyan-400">
                    Publish Event → POST /api/v1/events
                </span>
                <label class="inline-flex items-center gap-1.5 text-xs text-zinc-400 cursor-pointer">
                    <input
                        type="checkbox"
                        bind:checked={eventPrivate}
                        class="rounded border-zinc-700 bg-zinc-900 accent-cyan-400"
                    />
                    Private
                </label>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <input
                    type="text"
                    bind:value={eventName}
                    placeholder="event name (e.g. sensor/temp)"
                    required
                    class="rounded-md border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-cyan-500/60 focus:outline-none"
                />
                <input
                    type="text"
                    bind:value={eventFleet}
                    placeholder="fleet (optional)"
                    class="rounded-md border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-cyan-500/60 focus:outline-none"
                />
            </div>

            <textarea
                bind:value={eventData}
                rows="2"
                placeholder={'{"celsius": 23.4, "unit": "C"} or plain string'}
                class="w-full rounded-md border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-cyan-500/60 focus:outline-none"
            ></textarea>

            {#if publishError}
                <p class="rounded border border-rose-500/30 bg-rose-500/10 px-2.5 py-1.5 text-xs text-rose-300">
                    {publishError}
                </p>
            {/if}
            {#if publishSuccess}
                <p class="rounded border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1.5 text-xs text-emerald-300">
                    {publishSuccess}
                </p>
            {/if}

            <div class="flex justify-end">
                <button
                    type="submit"
                    disabled={publishing}
                    class="rounded-md bg-cyan-400 px-3 py-1.5 text-xs font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:opacity-50 cursor-pointer"
                >
                    {publishing ? 'Publishing…' : 'Emit Event'}
                </button>
            </div>
        </form>
    {/if}

    <div class={`telemetry-scroll overflow-y-auto divide-y divide-zinc-800/70 bg-zinc-950/60 ${maxHeightClass}`}>
        {#if filteredEvents.length === 0}
            <div class="flex h-full min-h-48 flex-col items-center justify-center px-6 text-center">
                <p class="font-mono text-xs uppercase tracking-widest text-zinc-500">No events captured</p>
                <p class="mt-1.5 max-w-xs text-xs text-zinc-500">
                    {#if prefix}
                        No events match prefix <span class="font-mono text-zinc-300">"{prefix}"</span>.
                    {:else}
                        Waiting for telemetry frames on <span class="font-mono text-zinc-300">/api/v1/ws</span>.
                    {/if}
                </p>
            </div>
        {:else}
            {#each filteredEvents as ev (ev.id + '-' + ev.published_at)}
                {@const payload = formatEventPayload(ev.data)}
                <article class="px-4 py-3 hover:bg-zinc-900/50 transition-colors">
                    <div class="flex flex-wrap items-center justify-between gap-2">
                        <div class="flex items-center gap-2 min-w-0">
                            <span class="font-mono text-[11px] text-zinc-500 shrink-0">
                                {formatEventTime(ev.published_at)}
                            </span>
                            <span class="truncate font-mono text-xs font-medium text-cyan-300">
                                {ev.name}
                            </span>
                            {#if ev.private}
                                <span class="rounded border border-zinc-700 bg-zinc-900 px-1 py-0.5 font-mono text-[9px] uppercase text-zinc-400">
                                    priv
                                </span>
                            {/if}
                        </div>
                        <div class="flex items-center gap-1.5 text-[11px] font-mono">
                            {#if ev.fleet}
                                <span class="rounded bg-zinc-800/90 px-1.5 py-0.5 text-zinc-300">
                                    {ev.fleet}
                                </span>
                            {/if}
                            <span class="text-zinc-500 truncate max-w-32" title={ev.source_name || 'api'}>
                                {ev.source_name || 'api'}
                            </span>
                        </div>
                    </div>

                    <pre
                        class={`mt-2 overflow-x-auto rounded-md border border-zinc-800/80 bg-zinc-900/80 px-2.5 py-1.5 font-mono text-[11px] leading-relaxed ${
                            payload.isJson ? 'text-emerald-200/90' : 'text-zinc-300'
                        }`}
                    >{payload.text}</pre>
                </article>
            {/each}
        {/if}
    </div>
</section>
