<script lang="ts">
    import { page, useForm } from '@inertiajs/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import { untrack } from 'svelte';
    import AuthLayout from '@/layouts/AuthLayout.svelte';
    import type { Auth } from '@/types/deviceos';

    interface AuthorizationRequest {
        response_type: string;
        client_id: string;
        redirect_uri: string;
        state: string;
        code_challenge: string;
        code_challenge_method: string;
    }

    let {
        client,
        request,
        canManage,
    }: { client: { name: string; redirect: string }; request: AuthorizationRequest; canManage: boolean } = $props();

    const auth = $derived(page.props.auth as Auth);
    const form = useForm({ ...untrack(() => request), approve: false });

    const reach = $derived(
        canManage
            ? 'It can do anything you can, including managing members and API tokens.'
            : 'It can operate devices, firmware and events, as you can.',
    );

    function answer(approve: boolean) {
        form.approve = approve;
        form.post('/oauth/authorize');
    }
</script>

<svelte:head>
    <title>Connect {client.name} · Atom</title>
</svelte:head>

<AuthLayout
    title={`Connect ${client.name}`}
    description={`${client.name} wants to control ${auth.team?.name} over MCP. ${reach}`}
>
    <dl class="panel grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 px-4 py-3">
        <dt class="text-fg-muted">Returns to</dt>
        <dd class="truncate font-mono">{client.redirect}</dd>
        <dt class="text-fg-muted">Signed in as</dt>
        <dd class="truncate">{auth.user?.email}</dd>
    </dl>

    <p class="text-fg-muted">Approve only an app you just connected yourself. You can revoke its token in team settings.</p>

    <div class="flex flex-col gap-2">
        <Button data-variant="solid" disabled={form.processing} focusableWhenDisabled onclick={() => answer(true)}>
            {form.processing && form.approve ? 'Connecting…' : `Allow ${client.name}`}
        </Button>
        <Button disabled={form.processing} focusableWhenDisabled onclick={() => answer(false)}>Deny</Button>
    </div>
</AuthLayout>
