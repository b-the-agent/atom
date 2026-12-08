<script lang="ts">
    import type { HTMLInputAttributes } from 'svelte/elements';

    type Props = HTMLInputAttributes & {
        id: string;
        label: string;
        value: string;
        error?: string;
    };

    let { id, label, value = $bindable(), error, ...rest }: Props = $props();
</script>

<div>
    <label for={id} class="block text-xs font-medium text-zinc-300">{label}</label>
    <input
        {id}
        bind:value
        aria-invalid={error ? 'true' : undefined}
        aria-describedby={error ? `${id}-error` : undefined}
        class={`mt-1.5 w-full rounded-lg border bg-zinc-900 px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus-visible:ring-2 focus-visible:ring-cyan-500/40 ${
            error ? 'border-rose-500/60' : 'border-zinc-800 focus:border-cyan-500/60'
        }`}
        {...rest}
    />
    {#if error}
        <p id={`${id}-error`} class="mt-1.5 text-xs text-rose-300">{error}</p>
    {/if}
</div>
