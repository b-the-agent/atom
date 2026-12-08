<script lang="ts">
    import { inertia, page, useForm } from '@inertiajs/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import { Field, FieldDescription, FieldError, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { untrack } from 'svelte';
    import AuthLayout from '@/layouts/AuthLayout.svelte';
    import { formatRelativeTime } from '@/lib/format';
    import type { Auth } from '@/types/deviceos';

    let {
        code,
        canManage,
        login,
    }: { code: string; canManage: boolean; login: { name: string; created_at: string } | null } = $props();

    const auth = $derived(page.props.auth as Auth);
    const form = useForm({ code: untrack(() => code.toUpperCase()) });

    const reach = $derived(
        canManage
            ? 'It can do anything you can, including managing members and API tokens.'
            : 'It can operate devices, firmware and events, as you can.',
    );

    function approve(event: SubmitEvent) {
        event.preventDefault();
        form.post('/cli/login');
    }
</script>

<svelte:head>
    <title>Sign in the Atom CLI · Atom</title>
</svelte:head>

<AuthLayout
    title="Sign in the Atom CLI"
    description={`Approve only a code you see in your own terminal. The CLI gets access to ${auth.team?.name}. ${reach}`}
>
    <form onsubmit={approve} class="flex flex-col gap-4">
        <Field name="code" invalid={form.errors.code ? true : undefined}>
            <FieldLabel>Code from your terminal</FieldLabel>
            <Input
                bind:value={form.code}
                required
                autocomplete="off"
                spellcheck={false}
                placeholder="ABCD-EFGH"
                class="font-mono tracking-[0.2em] uppercase"
                onValueChange={() => form.clearErrors('code')}
            />
            {#if form.errors.code}
                <FieldError match>{form.errors.code}</FieldError>
            {:else if login}
                <FieldDescription>
                    Requested by <span class="font-mono text-fg">{login.name}</span>
                    {formatRelativeTime(login.created_at)}. You are signed in as {auth.user?.email}.
                </FieldDescription>
            {:else}
                <FieldDescription>Signed in as {auth.user?.email}.</FieldDescription>
            {/if}
        </Field>

        <Button type="submit" data-variant="solid" disabled={form.processing} focusableWhenDisabled>
            {form.processing ? 'Approving…' : 'Approve sign-in'}
        </Button>
    </form>

    {#snippet footer()}
        <a href="/" use:inertia class="text-fg underline underline-offset-4">Cancel</a>
    {/snippet}
</AuthLayout>
