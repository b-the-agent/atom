<script lang="ts">
    import { Link, useForm } from '@inertiajs/svelte';
    import AuthCard from '@/components/AuthCard.svelte';
    import TextField from '@/components/TextField.svelte';

    const form = useForm({ name: '', email: '', password: '', password_confirmation: '' });

    function submit(e: SubmitEvent) {
        e.preventDefault();
        form.post('/register', { onFinish: () => form.reset('password', 'password_confirmation') });
    }
</script>

<svelte:head>
    <title>Create an account — DIY DeviceOS</title>
</svelte:head>

<AuthCard eyebrow="Control Plane" title="Create your account">
    <form onsubmit={submit} class="space-y-4" novalidate>
        <TextField
            id="name"
            label="Name"
            type="text"
            autocomplete="name"
            required
            bind:value={form.name}
            error={form.errors.name}
        />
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
            autocomplete="new-password"
            required
            minlength={8}
            bind:value={form.password}
            error={form.errors.password}
        />
        <TextField
            id="password_confirmation"
            label="Confirm password"
            type="password"
            autocomplete="new-password"
            required
            bind:value={form.password_confirmation}
            error={form.errors.password_confirmation}
        />

        <p class="text-xs text-zinc-400">
            You get a team of your own to register devices in. Teammates join by invitation.
        </p>

        <button
            type="submit"
            disabled={form.processing}
            class="w-full cursor-pointer rounded-lg bg-cyan-400 px-3.5 py-2 text-sm font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:cursor-not-allowed disabled:opacity-60"
        >
            {form.processing ? 'Creating account…' : 'Create account'}
        </button>
    </form>

    {#snippet footer()}
        Already have an account?
        <Link href="/login" class="font-medium text-cyan-300 hover:text-cyan-200">Sign in</Link>
    {/snippet}
</AuthCard>
