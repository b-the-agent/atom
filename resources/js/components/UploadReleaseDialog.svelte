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
    import { Field, FieldLabel } from '@ui-sdk/svelte/field';
    import { FileInput, FileInputDropzone, FileInputTrigger, formatFileSize } from '@ui-sdk/svelte/file-input';
    import { Input } from '@ui-sdk/svelte/input';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import SuggestField from '@/components/SuggestField.svelte';
    import { uploadFirmwareRelease } from '@/lib/api';
    import type { FirmwareRelease } from '@/types/atom';

    interface Props {
        open: boolean;
        fleets: string[];
        defaultFleet?: string;
        defaultPlatform?: string;
        onUploaded: (release: FirmwareRelease) => void;
    }

    let {
        open = $bindable(),
        fleets,
        defaultFleet = 'default',
        defaultPlatform = 'esp32',
        onUploaded,
    }: Props = $props();

    const platforms = ['esp32', 'esp32-cyd', 'esp32-s3', 'esp8266'];

    let files = $state<File[]>([]);
    let version = $state('');
    let platform = $state('esp32');
    let fleet = $state('default');
    let notes = $state('');
    let submitting = $state(false);
    let error = $state<string | null>(null);

    const file = $derived(files[0] ?? null);

    $effect(() => {
        if (open) {
            fleet = defaultFleet || 'default';
            platform = defaultPlatform || 'esp32';
        }
    });

    function reset() {
        files = [];
        version = '';
        notes = '';
        error = null;
    }

    function pickFiles(next: File[]) {
        files = next;
        error = null;
        const picked = next[0];
        if (picked && !version.trim()) {
            const match = picked.name.match(/v?(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)/);
            if (match) {
                version = match[1];
            }
        }
    }

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        if (!file) {
            error = 'Choose a firmware binary to upload.';
            return;
        }
        const trimmedVersion = version.trim();
        if (!trimmedVersion) {
            error = 'Enter a version, such as 1.2.0.';
            return;
        }

        submitting = true;
        error = null;
        try {
            const response = await uploadFirmwareRelease({
                file,
                version: trimmedVersion,
                platform: platform.trim() || 'esp32',
                fleet: fleet.trim() || 'default',
                notes: notes.trim(),
            });
            onUploaded(response.release);
            open = false;
        } catch (err) {
            error = err instanceof Error ? err.message : 'The firmware could not be uploaded.';
        } finally {
            submitting = false;
        }
    }
</script>

<Dialog bind:open onOpenChangeComplete={(isOpen) => !isOpen && reset()}>
    <DialogBackdrop />
    <DialogContent class="w-[min(34rem,calc(100vw-2rem))]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>Upload firmware</DialogTitle>
                <DialogDescription>
                    Adds a release that can be flashed to one device or rolled out to a fleet.
                </DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>

        <form onsubmit={submit} class="flex flex-col gap-4">
            <FileInput accept=".bin,application/octet-stream" value={files} onValueChange={pickFiles}>
                <FileInputDropzone class="py-6">
                    {#if file}
                        <p class="max-w-full truncate font-mono">{file.name}</p>
                        <p>{formatFileSize(file.size)}</p>
                        <FileInputTrigger data-size="sm" class="mt-2">Replace file</FileInputTrigger>
                    {:else}
                        <p>Drop a .bin image here</p>
                        <p>The server computes and stores its SHA-256.</p>
                        <FileInputTrigger data-size="sm" class="mt-2">Browse files</FileInputTrigger>
                    {/if}
                </FileInputDropzone>
            </FileInput>

            <div class="grid gap-4 sm:grid-cols-3">
                <Field>
                    <FieldLabel>Version</FieldLabel>
                    <Input bind:value={version} placeholder="1.2.0" class="font-mono" required />
                </Field>
                <SuggestField bind:value={platform} label="Platform" suggestions={platforms} placeholder="esp32" required />
                <SuggestField
                    bind:value={fleet}
                    label="Target fleet"
                    suggestions={['default', ...fleets]}
                    placeholder="default"
                />
            </div>

            <Field>
                <FieldLabel>Release notes</FieldLabel>
                <Textarea bind:value={notes} rows={3} placeholder="What changed in this build" />
            </Field>

            {#if error}
                <p role="alert" class="text-xs text-danger">{error}</p>
            {/if}

            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button type="submit" data-variant="solid" disabled={submitting || !file} focusableWhenDisabled>
                    {submitting ? 'Uploading…' : 'Upload release'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
