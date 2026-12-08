<script lang="ts" module>
    import type { ConnectionState, OtaStatus } from '@/types/atom';

    export type Tone = 'live' | 'idle' | 'busy' | 'warn' | 'danger';

    export function otaTone(status: OtaStatus): Tone {
        if (status === 'succeeded') {
            return 'live';
        }
        if (status === 'failed') {
            return 'danger';
        }
        if (status === 'deferred' || status === 'staged') {
            return 'warn';
        }
        return status === 'pending' ? 'idle' : 'busy';
    }

    export function connectionTone(state: ConnectionState): Tone {
        if (state === 'connected') {
            return 'live';
        }
        return state === 'disconnected' ? 'danger' : 'warn';
    }

    export const connectionLabel: Record<ConnectionState, string> = {
        connected: 'Live',
        connecting: 'Connecting',
        reconnecting: 'Reconnecting',
        disconnected: 'Disconnected',
    };
</script>

<script lang="ts">
    import type { Snippet } from 'svelte';

    interface Props {
        tone: Tone;
        pulse?: boolean;
        class?: string;
        children: Snippet;
    }

    let { tone, pulse = false, class: className = '', children }: Props = $props();

    const dot: Record<Tone, string> = {
        live: 'bg-signal',
        idle: 'bg-transparent ring-1 ring-inset ring-fg-subtle',
        busy: 'bg-fg',
        warn: 'bg-warn',
        danger: 'bg-danger',
    };
</script>

<span class={['inline-flex items-center gap-2 whitespace-nowrap', tone === 'idle' && 'text-fg-muted', className]}>
    <span
        class={['size-2 shrink-0 rounded-full', dot[tone]]}
        style:animation={pulse && tone === 'live' ? 'live-pulse 2s var(--ease-out) infinite' : undefined}
    ></span>
    {@render children()}
</span>
