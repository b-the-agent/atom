<script lang="ts">
    import EyeIcon from '@lucide/svelte/icons/eye';
    import EyeOffIcon from '@lucide/svelte/icons/eye-off';
    import { Field, FieldDescription, FieldError, FieldLabel } from '@ui-sdk/svelte/field';
    import { PasswordInput, PasswordInputControl, PasswordInputToggle } from '@ui-sdk/svelte/password-input';

    interface Props {
        value: string;
        label: string;
        name: string;
        autoComplete: 'current-password' | 'new-password';
        description?: string;
        minLength?: number;
        error?: string;
        onInput?: () => void;
    }

    let { value = $bindable(), label, name, autoComplete, description, minLength, error, onInput }: Props = $props();
</script>

<Field {name} invalid={error ? true : undefined}>
    <FieldLabel>{label}</FieldLabel>
    <PasswordInput bind:value {autoComplete} required onValueChange={onInput}>
        <PasswordInputControl minlength={minLength} />
        <PasswordInputToggle aria-label="Show password">
            {#snippet children(state)}
                {#if state.visible}
                    <EyeOffIcon aria-hidden="true" />
                {:else}
                    <EyeIcon aria-hidden="true" />
                {/if}
            {/snippet}
        </PasswordInputToggle>
    </PasswordInput>
    {#if description && !error}
        <FieldDescription>{description}</FieldDescription>
    {/if}
    <FieldError match="valueMissing">Enter a password.</FieldError>
    {#if minLength}
        <FieldError match="tooShort">Use at least {minLength} characters.</FieldError>
    {/if}
    {#if error}
        <FieldError match>{error}</FieldError>
    {/if}
</Field>
