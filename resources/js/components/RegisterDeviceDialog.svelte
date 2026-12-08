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
    import { Input } from '@ui-sdk/svelte/input';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/svelte/tabs';
    import CodeBlock from '@/components/CodeBlock.svelte';
    import CopyButton from '@/components/CopyButton.svelte';
    import SuggestField from '@/components/SuggestField.svelte';
    import { createDevice } from '@/lib/api';
    import { firmwareMain, platformioIni } from '@/lib/snippets';
    import type { CreateDeviceResponse, Device } from '@/types/deviceos';

    interface Props {
        open: boolean;
        fleets: string[];
        onCreated: (device: Device) => void;
    }

    let { open = $bindable(), fleets, onCreated }: Props = $props();

    const platforms = ['esp32', 'esp32-cyd', 'esp32-s3', 'esp8266'];

    let name = $state('');
    let fleet = $state('default');
    let platform = $state<string | null>('esp32');
    let firmwareVersion = $state('1.0.0');
    let submitting = $state(false);
    let error = $state<string | null>(null);
    let created = $state<CreateDeviceResponse | null>(null);

    const origin = $derived(typeof window !== 'undefined' ? window.location.origin : 'http://localhost:8000');

    const mainSnippet = $derived(created ? firmwareMain({ serverUrl: origin, token: created.token }) : '');
    const iniSnippet = $derived(created ? platformioIni(created.device.platform, created.device.firmware_version) : '');

    const curlSnippet = $derived(
        created
            ? `curl -X POST '${origin}/api/v1/events' \\
  -H 'Authorization: Bearer ${created.token}' \\
  -H 'Content-Type: application/json' \\
  -d '{"name":"device/boot","data":"{\\"uid\\":\\"${created.device.uid}\\"}","fleet":"${created.device.fleet}"}'`
            : '',
    );

    function reset() {
        name = '';
        fleet = 'default';
        platform = 'esp32';
        firmwareVersion = '1.0.0';
        error = null;
        created = null;
    }

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        const trimmedName = name.trim();
        if (!trimmedName) {
            error = 'Give the device a name.';
            return;
        }

        submitting = true;
        error = null;
        try {
            const response = await createDevice({
                name: trimmedName,
                fleet: fleet.trim() || 'default',
                platform: platform || 'esp32',
                firmware_version: firmwareVersion.trim() || '1.0.0',
            });
            created = response;
            onCreated(response.device);
        } catch (err) {
            error = err instanceof Error ? err.message : 'The device could not be registered.';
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
                <DialogTitle>{created ? `${created.device.name} is registered` : 'Register a device'}</DialogTitle>
                <DialogDescription>
                    {created
                        ? 'Copy the device token now. It is shown once and cannot be recovered.'
                        : 'Creates the device record and a token the device uses to connect.'}
                </DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>

        {#if !created}
            <form onsubmit={submit} class="flex flex-col gap-4">
                <Field>
                    <FieldLabel>Name</FieldLabel>
                    <Input bind:value={name} placeholder="greenhouse-sensor-01" required autocomplete="off" />
                </Field>

                <div class="grid gap-4 sm:grid-cols-2">
                    <SuggestField bind:value={fleet} label="Fleet" suggestions={['default', ...fleets]} placeholder="default" />
                    <Field>
                        <FieldLabel>Platform</FieldLabel>
                        <Select bind:value={platform} items={platforms}>
                            <SelectTrigger class="font-mono">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                {#each platforms as item (item)}
                                    <SelectItem value={item} class="font-mono">{item}</SelectItem>
                                {/each}
                            </SelectContent>
                        </Select>
                    </Field>
                </div>

                <Field>
                    <FieldLabel>Firmware version</FieldLabel>
                    <Input bind:value={firmwareVersion} placeholder="1.0.0" class="font-mono" />
                </Field>

                {#if error}
                    <p role="alert" class="text-xs text-danger">{error}</p>
                {/if}

                <div class="flex justify-end gap-2">
                    <DialogClose>Cancel</DialogClose>
                    <Button type="submit" data-variant="solid" disabled={submitting} focusableWhenDisabled>
                        {submitting ? 'Registering…' : 'Register device'}
                    </Button>
                </div>
            </form>
        {:else}
            <div class="flex flex-col gap-4">
                <div>
                    <p class="mb-1.5 text-xs font-medium text-fg-muted">Device token</p>
                    <div class="flex items-center gap-2 rounded-md border border-warn/50 bg-chrome py-1.5 ps-3 pe-1.5">
                        <code class="min-w-0 flex-1 text-xs break-all text-fg">{created.token}</code>
                        <CopyButton text={created.token} label="Copy token" showLabel />
                    </div>
                </div>

                <dl class="grid grid-cols-[5rem_minmax(0,1fr)] gap-y-1.5 text-sm">
                    <dt class="text-fg-muted">ID</dt>
                    <dd class="truncate font-mono text-xs leading-5">{created.device.uid}</dd>
                    <dt class="text-fg-muted">Fleet</dt>
                    <dd class="truncate font-mono text-xs leading-5">{created.device.fleet}</dd>
                    <dt class="text-fg-muted">Platform</dt>
                    <dd class="truncate font-mono text-xs leading-5">{created.device.platform}</dd>
                </dl>

                <Tabs defaultValue="main">
                    <TabsList aria-label="Firmware and connection snippets">
                        <TabsTab value="main" class="font-mono">src/main.cpp</TabsTab>
                        <TabsTab value="ini" class="font-mono">platformio.ini</TabsTab>
                        <TabsTab value="curl" class="font-mono">curl</TabsTab>
                    </TabsList>
                    <TabsPanel value="main" class="pt-3">
                        <CodeBlock code={mainSnippet} class="max-h-56" />
                    </TabsPanel>
                    <TabsPanel value="ini" class="pt-3">
                        <CodeBlock code={iniSnippet} class="max-h-56" />
                    </TabsPanel>
                    <TabsPanel value="curl" class="pt-3">
                        <CodeBlock code={curlSnippet} class="max-h-56" />
                    </TabsPanel>
                </Tabs>

                <div class="flex justify-end">
                    <DialogClose data-variant="solid">Done</DialogClose>
                </div>
            </div>
        {/if}
    </DialogContent>
</Dialog>
