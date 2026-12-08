<script lang="ts">
    import CopyButton from '@/components/CopyButton.svelte';

    interface Props {
        code: string;
        label?: string;
        class?: string;
    }

    let { code, label = 'Copy code', class: className = '' }: Props = $props();
</script>

<div class={['relative flex overflow-hidden rounded-md border border-line bg-chrome', className]}>
    <div class="absolute end-1.5 top-1.5 rounded-md bg-chrome">
        <CopyButton text={code} {label} />
    </div>
    <pre class="scroll-thin min-w-0 flex-1 overflow-auto p-3 pe-10 text-xs leading-relaxed text-fg-muted">{code}</pre>
</div>
