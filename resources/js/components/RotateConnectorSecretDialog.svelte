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
    import { PasswordInput, PasswordInputControl, PasswordInputToggle } from '@ui-sdk/svelte/password-input';
    import { ConnectorApiError, failureMessage, rotateConnectorSecret } from '@/lib/connectors';
    import type { Connector } from '@/types/atom';

    interface Props {
        open: boolean;
        connector: Connector | null;
        onRotated: (connector: Connector) => void;
    }

    let { open = $bindable(), connector, onRotated }: Props = $props();

    let secret = $state('');
    let submitting = $state(false);
    let error = $state<string | null>(null);

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        if (!connector) {
            return;
        }
        submitting = true;
        error = null;
        try {
            onRotated(await rotateConnectorSecret(connector.name, secret));
            open = false;
        } catch (err) {
            error =
                err instanceof ConnectorApiError && err.fields.secret
                    ? err.fields.secret
                    : failureMessage(err, 'The secret was not saved.');
        } finally {
            submitting = false;
        }
    }
</script>

<Dialog
    bind:open
    onOpenChangeComplete={(isOpen) => {
        if (!isOpen) {
            secret = '';
            error = null;
        }
    }}
>
    <DialogBackdrop />
    <DialogContent class="w-[min(28rem,calc(100vw-2rem))]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>Rotate secret</DialogTitle>
                <DialogDescription>
                    The new secret replaces <span class="font-mono">{connector?.name}</span>'s current one for every
                    call from now on.
                </DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>

        <form onsubmit={submit} class="flex flex-col gap-4">
            <Field invalid={error ? true : undefined}>
                <FieldLabel>New secret</FieldLabel>
                <PasswordInput bind:value={secret} autoComplete="off" required onValueChange={() => (error = null)}>
                    <PasswordInputControl
                        class="font-mono"
                        maxlength={8000}
                        placeholder={connector?.auth_type === 'basic' ? 'user:password' : ''}
                    />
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
                {#if error}
                    <FieldError match>{error}</FieldError>
                {:else}
                    <FieldDescription>
                        Current secret <span class="font-mono">{connector?.secret_hint}</span>
                    </FieldDescription>
                {/if}
                <FieldError match="valueMissing">Enter the new secret.</FieldError>
            </Field>

            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button type="submit" data-variant="solid" disabled={submitting} focusableWhenDisabled>
                    {submitting ? 'Saving…' : 'Save secret'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
