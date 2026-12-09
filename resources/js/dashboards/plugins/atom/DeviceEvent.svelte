<script lang="ts">
    import type { BaseComponentProps } from '@json-render/svelte';
    import { onMount } from 'svelte';
    import { dashboardSource } from '../../context';
    import { spanStyle } from '../layout/span';
    import Missing from './Missing.svelte';
    import OnOff from './OnOff.svelte';
    import { ago, onOff, shown } from './state';

    let {
        props,
    }: BaseComponentProps<{ device?: number; event: string; field?: string; label?: string; span?: number }> = $props();

    const source = dashboardSource();
    // Without a device, the widget shows the event from any source, such as the CLI or an app.
    const device = $derived(props.device ? source.devices[props.device] : undefined);
    const latest = $derived(
        props.event && (device || !props.device) ? source.latestEvent(device?.id ?? 0, props.event) : undefined,
    );

    // An event's data is often JSON, such as {"state":"on"}; a field picks one value out of it.
    const value = $derived.by(() => {
        if (!latest) {
            return undefined;
        }
        let data: unknown = latest.data;
        try {
            data = JSON.parse(latest.data);
        } catch {
            // Plain text data.
        }
        if (props.field && data && typeof data === 'object') {
            return (data as Record<string, unknown>)[props.field];
        }
        return data;
    });
    const on = $derived(onOff(value));

    let now = $state(Date.now());
    onMount(() => {
        const timer = setInterval(() => (now = Date.now()), 15000);
        return () => clearInterval(timer);
    });
    const when = $derived.by(() => {
        if (!latest) {
            return undefined;
        }
        const from = !device && latest.source ? ` · from ${latest.source}` : '';
        return ago(latest.published_at, now) + from;
    });
</script>

<div class="min-w-0" style={spanStyle(props.span)}>
    {#if props.device && !device}
        <Missing text="Pick a device" />
    {:else if !props.event}
        <Missing text={device ? `Pick an event ${device.name} publishes` : 'Pick an event'} />
    {:else if latest === undefined}
        <p class="text-xs text-fg-muted">Loading {props.event}…</p>
    {:else if latest === null}
        <div class="flex flex-col gap-1">
            <span class="text-xs text-fg-muted">{props.label || props.event}</span>
            <span class="text-sm text-fg-muted">
                {device ? `${device.name} hasn't sent ${props.event} yet` : `Nobody has sent ${props.event} yet`}
            </span>
        </div>
    {:else if on !== undefined}
        <OnOff {on} label={props.label || props.event} text={on ? 'On' : 'Off'} detail={when} />
    {:else}
        <div class="flex min-w-0 flex-col gap-1">
            <span class="truncate text-xs text-fg-muted">{props.label || props.event}</span>
            <span class="truncate font-mono text-2xl" title={latest.data}>{shown(value)}</span>
            <span class="text-xs text-fg-subtle">{when}</span>
        </div>
    {/if}
</div>
