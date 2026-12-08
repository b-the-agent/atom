<script lang="ts">
    import { inertia, useForm } from '@inertiajs/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import AuthLayout from '@/layouts/AuthLayout.svelte';
    import type { Team, TeamRole } from '@/types/deviceos';

    let { team, role, token }: { team: Team; role: TeamRole; token: string } = $props();

    const form = useForm({});

    const roleSummary = $derived(
        role === 'admin'
            ? 'As an admin you operate its devices and manage its people and API tokens.'
            : 'As a member you operate its devices, firmware and events.',
    );

    function accept(event: SubmitEvent) {
        event.preventDefault();
        form.post(`/invitations/${token}`);
    }
</script>

<svelte:head>
    <title>Join {team.name} · Atom</title>
</svelte:head>

<AuthLayout title={`Join ${team.name}`} description={`${roleSummary} You keep your own team.`}>
    <form onsubmit={accept} class="flex flex-col gap-4">
        <Button type="submit" data-variant="solid" disabled={form.processing} focusableWhenDisabled>
            {form.processing ? 'Joining…' : `Join ${team.name}`}
        </Button>
    </form>

    {#snippet footer()}
        <a href="/" use:inertia class="text-fg underline underline-offset-4">Not now</a>
    {/snippet}
</AuthLayout>
