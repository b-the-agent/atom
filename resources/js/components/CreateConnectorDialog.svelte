<script lang="ts">
    import EyeIcon from '@lucide/svelte/icons/eye';
    import EyeOffIcon from '@lucide/svelte/icons/eye-off';
    import XIcon from '@lucide/svelte/icons/x';
    import { Button } from '@ui-sdk/svelte/button';
    import {
        Dialog,
        DialogBackdrop,
        DialogClose,
        DialogContent,
        DialogDescription,
        DialogTitle,
    } from '@ui-sdk/svelte/dialog';
    import { Field, FieldDescription, FieldError, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { PasswordInput, PasswordInputControl, PasswordInputToggle } from '@ui-sdk/svelte/password-input';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { authLabel, ConnectorApiError, createConnector, failureMessage } from '@/lib/connectors';
    import type { Connector, ConnectorAuthType } from '@/types/atom';

    interface Props {
        open: boolean;
        onCreated: (connector: Connector) => void;
    }

    let { open = $bindable(), onCreated }: Props = $props();

    const authItems = (Object.keys(authLabel) as ConnectorAuthType[]).map((value) => ({ value, label: authLabel[value] }));

    const authHelp: Record<ConnectorAuthType, string> = {
        bearer: 'Sent as Authorization: Bearer <secret>.',
        header: 'Sent in the header you name.',
        query: 'Added to every URL as the query parameter you name.',
        basic: 'Sent as basic auth. Enter the secret as user:password.',
        none: 'The service needs no credential.',
    };

    let name = $state('');
    let baseUrl = $state('https://');
    let authType = $state<string | null>('bearer');
    let authName = $state('');
    let secret = $state('');
    let submitting = $state(false);
    let errors = $state<Record<string, string>>({});
    let error = $state<string | null>(null);

    const auth = $derived((authType ?? 'bearer') as ConnectorAuthType);
    const needsName = $derived(auth === 'header' || auth === 'query');

    function reset() {
        name = '';
        baseUrl = 'https://';
        authType = 'bearer';
        authName = '';
        secret = '';
        errors = {};
        error = null;
    }

    function clear(field: string) {
        if (errors[field]) {
            const { [field]: _, ...rest } = errors;
            errors = rest;
        }
    }

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        submitting = true;
        errors = {};
        error = null;
        try {
            const connector = await createConnector({
                name: name.trim(),
                base_url: baseUrl.trim(),
                auth_type: auth,
                auth_name: needsName ? authName.trim() : '',
                secret: auth === 'none' ? '' : secret,
            });
            onCreated(connector);
            open = false;
        } catch (err) {
            if (err instanceof ConnectorApiError && Object.keys(err.fields).length > 0) {
                errors = err.fields;
                const shown = ['name', 'base_url', 'auth_type', 'auth_name', 'secret'];
                const other = Object.entries(err.fields).find(([field]) => !shown.includes(field));
                error = other ? other[1] : null;
            } else {
                error = failureMessage(err, 'The connector could not be created.');
            }
        } finally {
            submitting = false;
        }
    }
</script>

<Dialog bind:open onOpenChangeComplete={(isOpen) => !isOpen && reset()}>
    <DialogBackdrop />
    <DialogContent class="w-[min(32rem,calc(100vw-2rem))]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>New connector</DialogTitle>
                <DialogDescription>
                    Store a credential for an outside service. Devices call it through Atom and never see the secret.
                </DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>

        <form onsubmit={submit} class="flex flex-col gap-4">
            <Field invalid={errors.name ? true : undefined}>
                <FieldLabel>Name</FieldLabel>
                <Input
                    bind:value={name}
                    placeholder="firecrawl"
                    class="font-mono"
                    required
                    maxlength={64}
                    autocomplete="off"
                    onValueChange={() => clear('name')}
                />
                {#if errors.name}
                    <FieldError match>{errors.name}</FieldError>
                {:else}
                    <FieldDescription>Lowercase letters, digits and dashes.</FieldDescription>
                {/if}
            </Field>

            <Field invalid={errors.base_url ? true : undefined}>
                <FieldLabel>Base URL</FieldLabel>
                <Input
                    bind:value={baseUrl}
                    placeholder="https://api.firecrawl.dev"
                    class="font-mono"
                    required
                    maxlength={2000}
                    autocomplete="off"
                    spellcheck={false}
                    onValueChange={() => clear('base_url')}
                />
                {#if errors.base_url}
                    <FieldError match>{errors.base_url}</FieldError>
                {:else}
                    <FieldDescription>Operation paths are added to it. Calls go only to public addresses.</FieldDescription>
                {/if}
            </Field>

            <div class={['grid gap-4', needsName && 'sm:grid-cols-2']}>
                <Field invalid={errors.auth_type ? true : undefined}>
                    <FieldLabel>Authentication</FieldLabel>
                    <Select bind:value={authType} items={authItems}>
                        <SelectTrigger class="justify-between">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            {#each authItems as item (item.value)}
                                <SelectItem value={item.value}>{item.label}</SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                    {#if errors.auth_type}
                        <FieldError match>{errors.auth_type}</FieldError>
                    {/if}
                </Field>
                {#if needsName}
                    <Field invalid={errors.auth_name ? true : undefined}>
                        <FieldLabel>{auth === 'header' ? 'Header name' : 'Parameter name'}</FieldLabel>
                        <Input
                            bind:value={authName}
                            placeholder={auth === 'header' ? 'X-API-Key' : 'api_key'}
                            class="font-mono"
                            maxlength={100}
                            autocomplete="off"
                            onValueChange={() => clear('auth_name')}
                        />
                        {#if errors.auth_name}
                            <FieldError match>{errors.auth_name}</FieldError>
                        {/if}
                    </Field>
                {/if}
            </div>
            <p class="-mt-2 text-xs text-fg-muted">{authHelp[auth]}</p>

            {#if auth !== 'none'}
                <Field invalid={errors.secret ? true : undefined}>
                    <FieldLabel>Secret</FieldLabel>
                    <PasswordInput bind:value={secret} autoComplete="off" onValueChange={() => clear('secret')}>
                        <PasswordInputControl class="font-mono" maxlength={8000} placeholder={auth === 'basic' ? 'user:password' : ''} />
                        <PasswordInputToggle aria-label="Show secret">
                            {#snippet children(state)}
                                {#if state.visible}
                                    <EyeOffIcon aria-hidden="true" />
                                {:else}
                                    <EyeIcon aria-hidden="true" />
                                {/if}
                            {/snippet}
                        </PasswordInputToggle>
                    </PasswordInput>
                    {#if errors.secret}
                        <FieldError match>{errors.secret}</FieldError>
                    {:else}
                        <FieldDescription>Write-only. Atom shows only its last characters after you save it.</FieldDescription>
                    {/if}
                </Field>
            {/if}

            {#if error}
                <p role="alert" class="text-xs text-danger">{error}</p>
            {/if}

            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button type="submit" data-variant="solid" disabled={submitting} focusableWhenDisabled>
                    {submitting ? 'Creating…' : 'Create connector'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
