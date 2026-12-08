<script lang="ts">
    import SearchIcon from '@lucide/svelte/icons/search';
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
    import { Input, InputGroup } from '@ui-sdk/svelte/input';
    import { addDevicesToFleet } from '@/lib/api';
    import type { FleetShowProps, OtaDeployment } from '@/types/atom';

    interface Props {
        open: boolean;
        fleet: string;
        devices: FleetShowProps['otherDevices'];
        onAdded: (count: number, deployments: OtaDeployment[]) => void;
    }

    let { open = $bindable(), fleet, devices, onAdded }: Props = $props();

    let selected = $state<number[]>([]);
    let search = $state('');
    let submitting = $state(false);
    let error = $state<string | null>(null);

    const shown = $derived.by(() => {
        const q = search.trim().toLowerCase();
        return q ? devices.filter((d) => [d.name, d.uid, d.fleet].some((f) => f.toLowerCase().includes(q))) : devices;
    });

    function toggle(id: number, checked: boolean) {
        selected = checked ? [...selected, id] : selected.filter((s) => s !== id);
    }

    function reset() {
        selected = [];
        search = '';
        error = null;
    }

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        submitting = true;
        error = null;
        try {
            const res = await addDevicesToFleet(fleet, selected);
            onAdded(res.devices.length, res.deployments);
            open = false;
        } catch (err) {
            error = err instanceof Error ? err.message : 'The devices were not moved.';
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
                <DialogTitle>Add devices to {fleet}</DialogTitle>
                <DialogDescription>
                    They leave their current fleet. Devices that aren't on this fleet's released firmware start
                    updating to it.
                </DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>

        <form onsubmit={submit} class="flex flex-col gap-4">
            {#if devices.length === 0}
                <p class="text-fg-muted">Every device in this team is already in this fleet.</p>
            {:else}
                <InputGroup class="items-center gap-2 ps-2.5">
                    <SearchIcon size={14} aria-hidden="true" />
                    <Input type="search" aria-label="Search devices" placeholder="Search devices" bind:value={search} />
                </InputGroup>
                <ul class="scroll-thin -mx-1 max-h-72 overflow-y-auto">
                    {#each shown as device (device.id)}
                        <li>
                            <label class="flex w-full cursor-pointer items-center gap-3 rounded-md px-1 py-1.5 hover:bg-raised">
                                <Checkbox
                                    checked={selected.includes(device.id)}
                                    onCheckedChange={(checked) => toggle(device.id, checked === true)}
                                >
                                    <CheckboxIndicator />
                                </Checkbox>
                                <span class="min-w-0 flex-1 truncate">{device.name}</span>
                                <span class="font-mono text-xs text-fg-muted">{device.fleet || 'default'}</span>
                            </label>
                        </li>
                    {:else}
                        <li class="px-1 py-6 text-center text-fg-muted">No devices match.</li>
                    {/each}
                </ul>
            {/if}

            {#if error}
                <p role="alert" class="text-xs text-danger">{error}</p>
            {/if}

            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button
                    type="submit"
                    data-variant="solid"
                    disabled={submitting || selected.length === 0}
                    focusableWhenDisabled
                >
                    {submitting ? 'Moving…' : selected.length > 1 ? `Add ${selected.length} devices` : 'Add device'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
