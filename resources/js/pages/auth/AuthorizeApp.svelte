<script lang="ts">
    import { page, useForm } from '@inertiajs/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import { Field, FieldDescription, FieldLabel } from '@ui-sdk/svelte/field';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { untrack } from 'svelte';
    import AuthLayout from '@/layouts/AuthLayout.svelte';
    import type { Auth } from '@/types/atom';

    interface AuthorizationRequest {
        response_type: string;
        client_id: string;
        redirect_uri: string;
        state: string;
        code_challenge: string;
        code_challenge_method: string;
        scope: string;
    }

    let {
        client,
        request,
        canManage,
        permissions = [],
        fleets = [],
    }: {
        client: { name: string; redirect: string };
        request: AuthorizationRequest;
        canManage: boolean;
        permissions?: { name: string; description: string }[];
        fleets?: string[];
    } = $props();

    const auth = $derived(page.props.auth as Auth);
    const form = useForm({ ...untrack(() => request), fleet: '', approve: false });

    const fleetChoices = $derived([
        { value: '', label: 'All fleets' },
        ...fleets.map((name) => ({ value: name, label: name })),
    ]);

    const reach = $derived(
        permissions.length > 0
            ? 'It asks for only what is listed below.'
            : canManage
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
    description={`${client.name} wants to control ${auth.team?.name}. ${reach}`}
>
    {#if permissions.length > 0}
        <ul class="panel divide-y divide-line" aria-label="Permissions">
            {#each permissions as permission (permission.name)}
                <li class="flex flex-col gap-0.5 px-4 py-2.5">
                    <span>{permission.description}</span>
                    <span class="font-mono text-xs text-fg-muted">{permission.name}</span>
                </li>
            {/each}
        </ul>
    {/if}

    {#if fleets.length > 0}
        <Field>
            <FieldLabel>Fleets it can reach</FieldLabel>
            <Select items={fleetChoices} value={form.fleet} onValueChange={(value) => (form.fleet = String(value ?? ''))}>
                <SelectTrigger class="justify-between">
                    <SelectValue />
                </SelectTrigger>
                <SelectContent>
                    {#each fleetChoices as item (item.value)}
                        <SelectItem value={item.value}>{item.label}</SelectItem>
                    {/each}
                </SelectContent>
            </Select>
            <FieldDescription>Devices you add to these fleets later show up in {client.name} too.</FieldDescription>
        </Field>
    {/if}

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
