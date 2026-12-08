<script lang="ts">
    import type { Snippet } from 'svelte';

    type Props = {
        eyebrow: string;
        title: string;
        children: Snippet;
        footer?: Snippet;
    };

    let { eyebrow, title, children, footer }: Props = $props();
</script>

<main class="flex min-h-screen items-center justify-center bg-zinc-950 p-6 text-zinc-100">
    <div class="w-full max-w-sm">
        <div class="mb-6 flex items-center gap-3">
            <div
                class="flex h-9 w-9 items-center justify-center rounded-lg border border-cyan-500/30 bg-cyan-500/10 font-mono text-sm font-bold text-cyan-300"
                aria-hidden="true"
            >
                OS
            </div>
            <div>
                <p class="text-base font-semibold tracking-tight text-zinc-100">DIY DeviceOS</p>
                <p class="font-mono text-[11px] text-zinc-400">Telemetry &amp; Fleet Orchestration</p>
            </div>
        </div>

        <div class="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/70">
            <div class="border-b border-zinc-800 bg-zinc-900/90 px-5 py-4">
                <p class="font-mono text-[10px] uppercase tracking-widest text-cyan-400">{eyebrow}</p>
                <h1 class="mt-0.5 text-base font-semibold text-zinc-100">{title}</h1>
            </div>
            <div class="p-5">
                {@render children()}
            </div>
        </div>

        {#if footer}
            <p class="mt-4 text-center text-xs text-zinc-400">
                {@render footer()}
            </p>
        {/if}
    </div>
</main>
