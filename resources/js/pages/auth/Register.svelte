<script lang="ts">
    import { inertia, useForm } from '@inertiajs/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import { Field, FieldError, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import PasswordField from '@/components/PasswordField.svelte';
    import AuthLayout from '@/layouts/AuthLayout.svelte';

    const form = useForm({ name: '', email: '', password: '', password_confirmation: '' });

    function submit(event: SubmitEvent) {
        event.preventDefault();
        form.post('/register', { onFinish: () => form.reset('password', 'password_confirmation') });
    }
</script>

<svelte:head>
    <title>Create an account · Atom</title>
</svelte:head>

<AuthLayout
    title="Create your account"
    description="You get a team of your own to register devices in. Teammates join by invitation."
>
    <form onsubmit={submit} class="flex flex-col gap-4">
        <Field name="name" invalid={form.errors.name ? true : undefined}>
            <FieldLabel>Name</FieldLabel>
            <Input
                bind:value={form.name}
                required
                maxlength={255}
                autocomplete="name"
                onValueChange={() => form.clearErrors('name')}
            />
            <FieldError match="valueMissing">Enter your name.</FieldError>
            {#if form.errors.name}
                <FieldError match>{form.errors.name}</FieldError>
            {/if}
        </Field>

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
            autoComplete="new-password"
            description="At least 8 characters."
            minLength={8}
            error={form.errors.password}
            onInput={() => form.clearErrors('password')}
        />

        <PasswordField
            bind:value={form.password_confirmation}
            label="Confirm password"
            name="password_confirmation"
            autoComplete="new-password"
            error={form.errors.password_confirmation}
            onInput={() => form.clearErrors('password_confirmation')}
        />

        <Button type="submit" data-variant="solid" disabled={form.processing} focusableWhenDisabled>
            {form.processing ? 'Creating account…' : 'Create account'}
        </Button>
    </form>

    {#snippet footer()}
        Already have an account? <a href="/login" use:inertia class="text-fg underline underline-offset-4">Sign in</a>
    {/snippet}
</AuthLayout>
