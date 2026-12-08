<script lang="ts">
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
    import { Field, FieldDescription, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import { ApiError, createLedger } from '@/lib/api';
    import { directionLabel, scopeLabel } from '@/lib/ledgers';
    import type { Ledger, LedgerDirection, LedgerScope } from '@/types/deviceos';

    interface Props {
        open: boolean;
        onCreated: (ledger: Ledger) => void;
    }

    let { open = $bindable(), onCreated }: Props = $props();

    const scopeItems = (Object.keys(scopeLabel) as LedgerScope[]).map((value) => ({ value, label: scopeLabel[value] }));
    const directionItems = (Object.keys(directionLabel) as LedgerDirection[]).map((value) => ({
        value,
        label: directionLabel[value],
    }));

    const scopeHelp: Record<LedgerScope, string> = {
        device: 'One copy per device, named by its device ID.',
        fleet: 'One copy per fleet, shared by its devices.',
        team: 'One copy for the whole team.',
    };

    let name = $state('');
    let description = $state('');
    let scope = $state<string | null>('device');
    let direction = $state<string | null>('cloud_to_device');
    let submitting = $state(false);
    let error = $state<string | null>(null);

    function reset() {
        name = '';
        description = '';
        scope = 'device';
        direction = 'cloud_to_device';
        error = null;
    }

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        submitting = true;
        error = null;
        try {
            const ledger = await createLedger({
                name: name.trim(),
                description: description.trim(),
                scope: (scope ?? 'device') as LedgerScope,
                direction: (direction ?? 'cloud_to_device') as LedgerDirection,
            });
            onCreated(ledger);
            open = false;
        } catch (err) {
            if (err instanceof ApiError && err.status === 403) {
                error = 'Only team owners and admins can create ledgers. Ask one of them to add it.';
            } else {
                error = err instanceof Error ? err.message : 'The ledger could not be created.';
            }
        } finally {
            submitting = false;
        }
    }
</script>

<Dialog bind:open onOpenChangeComplete={(isOpen) => !isOpen && reset()}>
    <DialogBackdrop />
    <DialogContent class="w-[min(30rem,calc(100vw-2rem))]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>New ledger</DialogTitle>
                <DialogDescription>A JSON document synced between the cloud and your devices.</DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>

        <form onsubmit={submit} class="flex flex-col gap-4">
            <Field>
                <FieldLabel>Name</FieldLabel>
                <Input
                    bind:value={name}
                    placeholder="irrigation-settings"
                    class="font-mono"
                    required
                    maxlength={32}
                    pattern="[a-z0-9][a-z0-9\-]*"
                    autocomplete="off"
                />
                <FieldDescription>Lowercase letters, digits and dashes. Devices use this name.</FieldDescription>
            </Field>

            <Field>
                <FieldLabel>Description</FieldLabel>
                <Textarea bind:value={description} rows={2} maxlength={500} placeholder="What it holds and who reads it" />
            </Field>

            <div class="grid gap-4 sm:grid-cols-2">
                <Field>
                    <FieldLabel>Scope</FieldLabel>
                    <Select bind:value={scope} items={scopeItems}>
                        <SelectTrigger class="justify-between">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            {#each scopeItems as item (item.value)}
                                <SelectItem value={item.value}>{item.label}</SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                </Field>
                <Field>
                    <FieldLabel>Direction</FieldLabel>
                    <Select bind:value={direction} items={directionItems}>
                        <SelectTrigger class="justify-between">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            {#each directionItems as item (item.value)}
                                <SelectItem value={item.value}>{item.label}</SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                </Field>
            </div>
            <p class="-mt-2 text-xs text-fg-muted">
                {scopeHelp[(scope ?? 'device') as LedgerScope]}
                {direction === 'device_to_cloud'
                    ? 'Devices write it and the console shows it read-only.'
                    : 'You edit it here and devices receive every change.'}
            </p>

            {#if error}
                <p role="alert" class="text-xs text-danger">{error}</p>
            {/if}

            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button type="submit" data-variant="solid" disabled={submitting} focusableWhenDisabled>
                    {submitting ? 'Creating…' : 'Create ledger'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
