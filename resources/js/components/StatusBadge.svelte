<script lang="ts">
    import type { ConnectionState, OtaStatus } from '@/types/deviceos';

    type Props =
        | {
              kind: 'device';
              online: boolean;
              compact?: boolean;
          }
        | {
              kind: 'connection';
              state: ConnectionState;
              compact?: boolean;
          }
        | {
              kind: 'ota';
              status: OtaStatus;
              progress?: number;
              compact?: boolean;
          };

    let props: Props = $props();

    const connectionMeta = $derived.by(() => {
        if (props.kind !== 'connection') {
            return null;
        }
        switch (props.state) {
            case 'connected':
                return {
                    label: 'WS LIVE',
                    dot: 'bg-emerald-400',
                    ping: true,
                    pill: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300',
                };
            case 'connecting':
                return {
                    label: 'WS CONNECTING',
                    dot: 'bg-cyan-400',
                    ping: true,
                    pill: 'border-cyan-500/30 bg-cyan-500/10 text-cyan-300',
                };
            case 'reconnecting':
                return {
                    label: 'RECONNECTING',
                    dot: 'bg-amber-400',
                    ping: true,
                    pill: 'border-amber-500/30 bg-amber-500/10 text-amber-300',
                };
            default:
                return {
                    label: 'DISCONNECTED',
                    dot: 'bg-rose-400',
                    ping: false,
                    pill: 'border-rose-500/30 bg-rose-500/10 text-rose-300',
                };
        }
    });

    const otaMeta = $derived.by(() => {
        if (props.kind !== 'ota') {
            return null;
        }
        const pct =
            typeof props.progress === 'number' && props.progress > 0 && props.progress < 100
                ? ` ${Math.round(props.progress)}%`
                : '';
        switch (props.status) {
            case 'downloading':
                return {
                    label: `Downloading${pct}`,
                    dot: 'bg-cyan-400',
                    ping: true,
                    pill: 'border-cyan-500/30 bg-cyan-500/10 text-cyan-300',
                };
            case 'flashing':
                return {
                    label: `Flashing${pct}`,
                    dot: 'bg-amber-400',
                    ping: true,
                    pill: 'border-amber-500/30 bg-amber-500/10 text-amber-300',
                };
            case 'rebooting':
                return {
                    label: 'Rebooting',
                    dot: 'bg-violet-400',
                    ping: true,
                    pill: 'border-violet-500/30 bg-violet-500/10 text-violet-300',
                };
            case 'succeeded':
                return {
                    label: 'Succeeded',
                    dot: 'bg-emerald-400',
                    ping: false,
                    pill: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300',
                };
            case 'failed':
                return {
                    label: 'Failed',
                    dot: 'bg-rose-400',
                    ping: false,
                    pill: 'border-rose-500/30 bg-rose-500/10 text-rose-300',
                };
            default:
                return {
                    label: 'Pending',
                    dot: 'bg-zinc-400',
                    ping: true,
                    pill: 'border-zinc-700 bg-zinc-800/80 text-zinc-300',
                };
        }
    });
</script>

{#if props.kind === 'device'}
    <span
        class={`inline-flex items-center gap-1.5 rounded-full border font-mono uppercase tracking-wider ${
            props.compact ? 'px-2 py-0.5 text-[10px]' : 'px-2.5 py-0.5 text-[11px]'
        } ${
            props.online
                ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
                : 'border-zinc-700/80 bg-zinc-900 text-zinc-400'
        }`}
    >
        <span class="relative flex h-2 w-2">
            {#if props.online}
                <span class="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-400 opacity-60"></span>
            {/if}
            <span
                class={`relative inline-flex h-2 w-2 rounded-full ${
                    props.online ? 'bg-emerald-400' : 'bg-zinc-500'
                }`}
            ></span>
        </span>
        {props.online ? 'Online' : 'Offline'}
    </span>
{:else if connectionMeta}
    <span
        class={`inline-flex items-center gap-1.5 rounded-full border font-mono uppercase tracking-wider ${
            props.compact ? 'px-2 py-0.5 text-[10px]' : 'px-2.5 py-1 text-[11px]'
        } ${connectionMeta.pill}`}
    >
        <span class="relative flex h-2 w-2">
            {#if connectionMeta.ping}
                <span class={`absolute inline-flex h-full w-full animate-ping rounded-full opacity-60 ${connectionMeta.dot}`}></span>
            {/if}
            <span class={`relative inline-flex h-2 w-2 rounded-full ${connectionMeta.dot}`}></span>
        </span>
        {connectionMeta.label}
    </span>
{:else if otaMeta}
    <span
        class={`inline-flex items-center gap-1.5 rounded-full border font-mono uppercase tracking-wider ${
            props.compact ? 'px-2 py-0.5 text-[10px]' : 'px-2.5 py-0.5 text-[11px]'
        } ${otaMeta.pill}`}
    >
        <span class="relative flex h-2 w-2">
            {#if otaMeta.ping}
                <span class={`absolute inline-flex h-full w-full animate-ping rounded-full opacity-60 ${otaMeta.dot}`}></span>
            {/if}
            <span class={`relative inline-flex h-2 w-2 rounded-full ${otaMeta.dot}`}></span>
        </span>
        {otaMeta.label}
    </span>
{/if}
