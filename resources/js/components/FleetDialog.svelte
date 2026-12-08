<script lang="ts">
    import XIcon from '@lucide/svelte/icons/x';
    import { Button } from '@ui-sdk/svelte/button';
    import { Checkbox, CheckboxIndicator } from '@ui-sdk/svelte/checkbox';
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
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import SuggestField from '@/components/SuggestField.svelte';
    import { createFleet, updateFleet } from '@/lib/api';
    import type { Fleet } from '@/types/atom';

    interface Props {
        open: boolean;
        /** The fleet to edit; leave it out to create one. */
        fleet?: Fleet;
        onSaved: (fleet: Fleet) => void;
    }

    let { open = $bindable(), fleet, onSaved }: Props = $props();

    const platforms = ['esp32', 'esp32-cyd', 'esp32-s3', 'esp8266', 'argon', 'xenon'];

    let name = $state('');
    let description = $state('');
    let platform = $state('');
    let autoApprove = $state(false);
    let submitting = $state(false);
    let error = $state<string | null>(null);

    $effect(() => {
        if (open) {
            name = fleet?.name ?? '';
            description = fleet?.description ?? '';
            platform = fleet?.platform ?? '';
            autoApprove = fleet?.auto_approve ?? false;
            error = null;
        }
    });

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        submitting = true;
        error = null;
        const input = {
            name: name.trim(),
            description: description.trim(),
            platform: platform.trim(),
            auto_approve: autoApprove,
        };
        try {
            onSaved(fleet ? await updateFleet(fleet.name, input) : await createFleet(input));
            open = false;
        } catch (err) {
            error = err instanceof Error ? err.message : 'The fleet was not saved.';
        } finally {
            submitting = false;
        }
    }
</script>

<Dialog bind:open>
    <DialogBackdrop />
    <DialogContent class="w-[min(30rem,calc(100vw-2rem))]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>{fleet ? 'Fleet settings' : 'New fleet'}</DialogTitle>
                <DialogDescription>
                    {fleet
                        ? 'Renaming moves its devices, releases and fleet ledgers with it.'
                        : 'Devices in a fleet share a platform, firmware releases and the firmware they run.'}
                </DialogDescription>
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
                    placeholder="greenhouse-sensors"
                    class="font-mono"
                    required
                    maxlength={80}
                    pattern="[^/]+"
                    autocomplete="off"
                />
                <FieldDescription>Devices and releases refer to the fleet by this name.</FieldDescription>
            </Field>

            <Field>
                <FieldLabel>Description</FieldLabel>
                <Textarea bind:value={description} rows={2} maxlength={500} placeholder="What these devices do" />
            </Field>

            <div>
                <SuggestField bind:value={platform} label="Platform" suggestions={platforms} placeholder="Any" />
                <p class="mt-1.5 text-xs text-fg-muted">
                    Optional. When set, only firmware built for it can be released to the fleet.
                </p>
            </div>

            <label class="items-start">
                <Checkbox bind:checked={autoApprove} class="mt-0.5"><CheckboxIndicator /></Checkbox>
                <span>
                    Approve new devices automatically
                    <span class="block text-xs text-fg-muted">
                        Devices that register with this fleet's provisioning key skip quarantine. Anyone who has the key
                        can add a device.
                    </span>
                </span>
            </label>

            {#if error}
                <p role="alert" class="text-xs text-danger">{error}</p>
            {/if}

            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button type="submit" data-variant="solid" disabled={submitting} focusableWhenDisabled>
                    {submitting ? 'Saving…' : fleet ? 'Save changes' : 'Create fleet'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
