<script lang="ts">
    import CheckIcon from '@lucide/svelte/icons/check';
    import CopyIcon from '@lucide/svelte/icons/copy';
    import { Button } from '@ui-sdk/svelte/button';
    import { copyToClipboard } from '@/lib/format';

    interface Props {
        text: string;
        label: string;
        showLabel?: boolean;
    }

    let { text, label, showLabel = false }: Props = $props();

    let copied = $state(false);

    async function copy() {
        copied = await copyToClipboard(text);
        if (copied) {
            setTimeout(() => (copied = false), 1600);
        }
    }
</script>

<Button
    data-variant={showLabel ? undefined : 'ghost'}
    data-size="sm"
    aria-label={showLabel ? undefined : label}
    title={showLabel ? undefined : label}
    onclick={copy}
>
    {#if copied}
        <CheckIcon class="text-signal" aria-hidden="true" />
    {:else}
        <CopyIcon aria-hidden="true" />
    {/if}
    {#if showLabel}
        <span>{copied ? 'Copied' : label}</span>
    {/if}
</Button>
