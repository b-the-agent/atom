<script lang="ts">
    import { Link, useForm } from '@inertiajs/svelte';
    import AuthCard from '@/components/AuthCard.svelte';
    import TextField from '@/components/TextField.svelte';

    const form = useForm({ email: '', password: '', remember: false });

    function submit(e: SubmitEvent) {
        e.preventDefault();
        form.post('/login', { onFinish: () => form.reset('password') });
    }
</script>

<svelte:head>
    <title>Sign in — DIY DeviceOS</title>
</svelte:head>

<AuthCard eyebrow="Control Plane" title="Sign in to your fleet">
    <form onsubmit={submit} class="space-y-4" novalidate>
        <TextField
            id="email"
            label="Email"
            type="email"
            autocomplete="username"
            required
            bind:value={form.email}
            error={form.errors.email}
        />
        <TextField
            id="password"
            label="Password"
            type="password"
            autocomplete="current-password"
            required
            bind:value={form.password}
            error={form.errors.password}
        />

        <label class="flex items-center gap-2 text-xs text-zinc-300">
            <input
                type="checkbox"
                bind:checked={form.remember}
                class="h-3.5 w-3.5 rounded border-zinc-700 bg-zinc-900 accent-cyan-400"
            />
            Keep me signed in on this device
        </label>

        <button
            type="submit"
            disabled={form.processing}
            class="w-full cursor-pointer rounded-lg bg-cyan-400 px-3.5 py-2 text-sm font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:cursor-not-allowed disabled:opacity-60"
        >
            {form.processing ? 'Signing in…' : 'Sign in'}
        </button>
    </form>

    {#snippet footer()}
        New here?
        <Link href="/register" class="font-medium text-cyan-300 hover:text-cyan-200">Create an account</Link>
    {/snippet}
</AuthCard>
