<script lang="ts">
    import { Link, useForm } from '@inertiajs/svelte';
    import AuthCard from '@/components/AuthCard.svelte';
    import type { Team, TeamRole } from '@/types/deviceos';

    let { team, role, token }: { team: Team; role: TeamRole; token: string } = $props();

    const form = useForm({});

    function accept(e: SubmitEvent) {
        e.preventDefault();
        form.post(`/invitations/${token}`);
    }
</script>

<svelte:head>
    <title>Join {team.name} — DIY DeviceOS</title>
</svelte:head>

<AuthCard eyebrow="Team invitation" title={`Join ${team.name}`}>
    <form onsubmit={accept} class="space-y-4">
        <p class="text-sm text-zinc-300">
            You've been invited to <span class="font-semibold text-zinc-100">{team.name}</span> as
            {role === 'admin' ? 'an' : 'a'}
            <span class="font-mono text-cyan-300">{role}</span>. You'll see its devices, firmware, and events,
            and you keep your own team.
        </p>

        <button
            type="submit"
            disabled={form.processing}
            class="w-full cursor-pointer rounded-lg bg-cyan-400 px-3.5 py-2 text-sm font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:cursor-not-allowed disabled:opacity-60"
        >
            {form.processing ? 'Joining…' : `Join ${team.name}`}
        </button>
    </form>

    {#snippet footer()}
        <Link href="/" class="font-medium text-cyan-300 hover:text-cyan-200">Not now</Link>
    {/snippet}
</AuthCard>
