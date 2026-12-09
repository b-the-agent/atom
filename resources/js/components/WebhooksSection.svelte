<script lang="ts">
    import { router } from '@inertiajs/svelte';
    import { createConfirm } from '@ui-sdk/svelte/alert-dialog';
    import { Button } from '@ui-sdk/svelte/button';
    import { Field, FieldDescription, FieldError, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { toast } from '@ui-sdk/svelte/toast';
    import ConfirmDialog, { type ConfirmRequest } from '@/components/ConfirmDialog.svelte';
    import PasswordField from '@/components/PasswordField.svelte';
    import { createWebhook, deleteWebhook, testWebhook } from '@/lib/api';
    import { formatRelativeTime } from '@/lib/format';
    import type { Webhook } from '@/types/atom';

    let { webhooks }: { webhooks: Webhook[] } = $props();

    const confirm = createConfirm<ConfirmRequest>();
    let name = $state('');
    let url = $state('');
    let secret = $state('');
    let prefixes = $state('');
    let saving = $state(false);
    let error = $state<string | null>(null);

    async function handleCreate(event: SubmitEvent) {
        event.preventDefault();
        saving = true;
        error = null;
        try {
            const hook = await createWebhook({
                name: name.trim(),
                url: url.trim(),
                secret,
                prefixes: prefixes
                    .split(',')
                    .map((p) => p.trim())
                    .filter(Boolean),
            });
            name = url = secret = prefixes = '';
            router.reload({ only: ['webhooks'] });
            toast.success(`Added ${hook.name || hook.url}`);
        } catch (err) {
            error = err instanceof Error ? err.message : 'The webhook was not added.';
        } finally {
            saving = false;
        }
    }

    async function test(hook: Webhook) {
        try {
            const delivery = await testWebhook(hook.id);
            if (delivery.delivered_at) {
                toast.success(`${hook.name || 'The endpoint'} answered ${delivery.last_status}`);
            } else {
                toast.error('The test was not accepted', { description: delivery.last_error || undefined });
            }
        } catch (err) {
            toast.error('The test was not sent', { description: err instanceof Error ? err.message : undefined });
        }
    }

    async function remove(hook: Webhook) {
        const agreed = await confirm({
            title: `Delete ${hook.name || 'this webhook'}?`,
            description: 'Atom stops posting to it right away, and notices waiting to retry are dropped.',
            action: 'Delete webhook',
            destructive: true,
        });
        if (!agreed) {
            return;
        }
        try {
            await deleteWebhook(hook.id);
            router.reload({ only: ['webhooks'] });
        } catch (err) {
            toast.error('Webhook was not deleted', { description: err instanceof Error ? err.message : undefined });
        }
    }

    function filters(hook: Webhook): string {
        const parts = [hook.types.length ? hook.types.join(', ') : 'every type'];
        if (hook.prefixes.length) parts.push(`events ${hook.prefixes.join(', ')}`);
        if (hook.fleets.length) parts.push(`fleets ${hook.fleets.join(', ')}`);
        if (hook.device_ids.length) parts.push(`${hook.device_ids.length} devices`);
        return parts.join(' · ');
    }
</script>

<section aria-labelledby="webhooks-heading" class="border-t border-line py-6">
    <h2 id="webhooks-heading" class="text-base font-medium">Webhooks</h2>
    <p class="mt-1 text-fg-muted">
        Atom posts a signed notice when a device goes online or offline, an update finishes or fails, a rollout
        changes, or an event matches a prefix. Agents with an admin token can change what each endpoint gets.
    </p>

    <form onsubmit={handleCreate} class="mt-4 grid gap-3 sm:grid-cols-2">
        <Field name="name">
            <FieldLabel>Name</FieldLabel>
            <Input bind:value={name} maxlength={100} placeholder="b" autocomplete="off" />
        </Field>
        <Field name="url">
            <FieldLabel>URL</FieldLabel>
            <Input bind:value={url} type="url" required placeholder="https://b.raygen.dev/eve/v1/atom/events" />
            <FieldError match="valueMissing">Enter the https URL to post to.</FieldError>
        </Field>
        <PasswordField
            name="secret"
            label="Signing secret"
            bind:value={secret}
            autoComplete="new-password"
            minLength={16}
            description="At least 16 characters. The receiver checks the Atom-Signature header with it. Atom never shows it again."
        />
        <Field name="prefixes">
            <FieldLabel>Event prefixes</FieldLabel>
            <Input bind:value={prefixes} placeholder="motion/, alarm" autocomplete="off" />
            <FieldDescription>Device events starting with these are sent too. Leave empty for none.</FieldDescription>
        </Field>
        <div class="sm:col-span-2">
            <Button type="submit" data-variant="solid" disabled={saving} focusableWhenDisabled>
                {saving ? 'Adding…' : 'Add webhook'}
            </Button>
        </div>
    </form>

    {#if error}
        <p role="alert" class="mt-3 text-xs text-danger">{error}</p>
    {/if}

    {#if webhooks.length > 0}
        <div class="panel mt-5 overflow-x-auto">
            <table class="data-table">
                <thead>
                    <tr>
                        <th>Endpoint</th>
                        <th>Sends</th>
                        <th>Added</th>
                        <th><span class="sr-only">Actions</span></th>
                    </tr>
                </thead>
                <tbody>
                    {#each webhooks as hook (hook.id)}
                        <tr>
                            <td class="min-w-0">
                                <span class="font-medium text-fg">{hook.name || 'Webhook'}</span>
                                {#if !hook.enabled}<span class="text-fg-muted">{' · paused'}</span>{/if}
                                <span class="block font-mono text-xs break-all text-fg-muted">{hook.url}</span>
                            </td>
                            <td class="text-fg-muted">{filters(hook)}</td>
                            <td class="text-fg-muted">{formatRelativeTime(hook.created_at)}</td>
                            <td class="text-end whitespace-nowrap">
                                <Button data-size="sm" onclick={() => void test(hook)}>Test</Button>
                                <Button data-size="sm" data-variant="destructive" onclick={() => void remove(hook)}>Delete</Button>
                            </td>
                        </tr>
                    {/each}
                </tbody>
            </table>
        </div>
    {/if}
</section>

<ConfirmDialog {confirm} />
