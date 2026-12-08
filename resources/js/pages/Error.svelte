<script lang="ts">
    let { status, message }: { status: number; message?: string } = $props();
</script>

<main class="min-h-screen flex items-center justify-center bg-zinc-950 text-zinc-100 p-6">
    <div class="max-w-md w-full border border-zinc-800 bg-zinc-900/70 rounded-xl p-6 text-center">
        <p class="font-mono text-sm text-cyan-400">{status}</p>
        <h1 class="mt-2 text-xl font-semibold">{message || 'Something went wrong'}</h1>
        <a
            href="/"
            class="mt-5 inline-flex items-center justify-center rounded-lg bg-zinc-100 px-4 py-2 text-sm font-medium text-zinc-950 hover:bg-white transition"
        >
            Back to Control Plane
        </a>
    </div>
</main>
