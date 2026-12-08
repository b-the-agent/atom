<script lang="ts">
    let { laravelVersion }: { laravelVersion: string } = $props();
</script>

<main class="min-h-screen flex items-center justify-center bg-zinc-950 text-zinc-100 p-6">
    <div class="max-w-lg w-full border border-zinc-800 bg-zinc-900/70 rounded-xl p-8">
        <p class="font-mono text-xs uppercase tracking-widest text-cyan-400">DIY DeviceOS</p>
        <h1 class="mt-2 text-2xl font-semibold tracking-tight">Fleet Control Plane</h1>
        <p class="mt-2 text-sm text-zinc-400">
            Powered by Laravel for Go {laravelVersion}, Inertia.js, Svelte 5, and SQLite.
        </p>
    </div>
</main>
