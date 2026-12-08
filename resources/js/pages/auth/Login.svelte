<script lang="ts">
    import { inertia, useForm } from '@inertiajs/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import { Checkbox, CheckboxIndicator } from '@ui-sdk/svelte/checkbox';
    import { Field, FieldError, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import PasswordField from '@/components/PasswordField.svelte';
    import AuthLayout from '@/layouts/AuthLayout.svelte';

    const form = useForm({ email: '', password: '', remember: false });

    function submit(event: SubmitEvent) {
        event.preventDefault();
        form.post('/login', { onFinish: () => form.reset('password') });
    }
</script>

<svelte:head>
    <title>Sign in · Atom</title>
</svelte:head>

<AuthLayout title="Sign in" description="Manage your devices, firmware and team.">
    <form onsubmit={submit} class="flex flex-col gap-4">
        <Field name="email" invalid={form.errors.email ? true : undefined}>
            <FieldLabel>Email</FieldLabel>
            <Input
                type="email"
                bind:value={form.email}
                required
                autocomplete="username"
                onValueChange={() => form.clearErrors('email')}
            />
            <FieldError match="valueMissing">Enter your email address.</FieldError>
            <FieldError match="typeMismatch">Enter an email address like you@example.com.</FieldError>
            {#if form.errors.email}
                <FieldError match>{form.errors.email}</FieldError>
            {/if}
        </Field>

        <PasswordField
            bind:value={form.password}
            label="Password"
            name="password"
            autoComplete="current-password"
            error={form.errors.password}
            onInput={() => form.clearErrors('password')}
        />

        <label>
            <Checkbox bind:checked={form.remember}><CheckboxIndicator /></Checkbox>
            Keep me signed in on this device
        </label>

        <Button type="submit" data-variant="solid" disabled={form.processing} focusableWhenDisabled>
            {form.processing ? 'Signing in…' : 'Sign in'}
        </Button>
    </form>

    {#snippet footer()}
        New to Atom? <a href="/register" use:inertia class="text-fg underline underline-offset-4">Create an account</a>
    {/snippet}
</AuthLayout>
