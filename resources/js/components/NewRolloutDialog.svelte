<script lang="ts">
    import PlusIcon from '@lucide/svelte/icons/plus';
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
    import {
        SegmentedControl,
        SegmentedControlIndicator,
        SegmentedControlItem,
    } from '@ui-sdk/svelte/segmented-control';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { Toggle, ToggleGroup } from '@ui-sdk/svelte/toggle';
    import SuggestField from '@/components/SuggestField.svelte';
    import { createRollout } from '@/lib/api';
    import type { Device, FirmwareRelease, Rollout, WaveSpec } from '@/types/atom';

    interface Props {
        open: boolean;
        releases: FirmwareRelease[];
        devices: Device[];
        fleets: string[];
        onCreated: (rollout: Rollout) => void;
    }

    let { open = $bindable(), releases, devices, fleets, onCreated }: Props = $props();

    type Selector = 'tag' | 'devices' | 'rest';

    type WaveDraft = {
        key: number;
        selector: Selector;
        tag: string;
        devices: string;
        soak: string;
        checks: string[];
        expressions: string;
    };

    const checkOptions = [
        { value: 'came_back', label: 'Came back' },
        { value: 'stayed_up', label: 'Stayed up' },
        { value: 'no_crash_reboots', label: 'No crash reboots' },
        { value: 'manual', label: 'Manual' },
    ];

    let nextKey = 0;
    let releaseId = $state<string | null>(null);
    let fleet = $state('');
    let waves = $state<WaveDraft[]>([]);
    let submitting = $state(false);
    let error = $state<string | null>(null);

    function draft(selector: Selector, checks: string[], soak = ''): WaveDraft {
        nextKey += 1;
        return { key: nextKey, selector, tag: '', devices: '', soak, checks, expressions: '' };
    }

    function reset() {
        const latest = releases[0];
        releaseId = latest ? String(latest.id) : null;
        fleet = latest?.fleet || 'default';
        waves = [draft('tag', ['came_back', 'stayed_up', 'no_crash_reboots', 'manual'], '30m'), draft('rest', ['came_back'])];
        error = null;
    }

    $effect(() => {
        if (open) {
            reset();
        }
    });

    const releaseItems = $derived(
        releases.map((r) => ({ value: String(r.id), label: `v${r.version} · ${r.platform} · ${r.fleet || 'default'}` })),
    );

    const fleetDevices = $derived(devices.filter((d) => (d.fleet || 'default') === (fleet.trim() || 'default')));
    const tagSuggestions = $derived(Array.from(new Set(fleetDevices.flatMap((d) => d.tags ?? []))).sort());

    function pickRelease(value: string | null) {
        releaseId = value;
        const release = releases.find((r) => String(r.id) === value);
        if (release) {
            fleet = release.fleet || 'default';
        }
    }

    function addWave() {
        const last = waves.at(-1);
        // A new wave goes before a trailing rest-of-fleet wave, which has to stay last.
        if (last?.selector === 'rest') {
            waves = [...waves.slice(0, -1), draft('tag', ['came_back', 'manual']), last];
        } else {
            waves = [...waves, draft('tag', ['came_back', 'manual'])];
        }
    }

    function removeWave(key: number) {
        waves = waves.filter((w) => w.key !== key);
    }

    function splitList(raw: string): string[] {
        return raw
            .split(/[,\n]/)
            .map((s) => s.trim())
            .filter(Boolean);
    }

    function toSpec(wave: WaveDraft): WaveSpec {
        const spec: WaveSpec = {
            checks: [...checkOptions.map((c) => c.value).filter((c) => wave.checks.includes(c)), ...splitList(wave.expressions)],
        };
        if (wave.soak.trim()) {
            spec.soak = wave.soak.trim();
        }
        if (wave.selector === 'rest') {
            spec.rest = true;
        } else if (wave.selector === 'tag') {
            spec.tag = wave.tag.trim();
        } else {
            spec.devices = splitList(wave.devices);
        }
        return spec;
    }

    async function submit(e: SubmitEvent) {
        e.preventDefault();
        if (!releaseId) {
            error = 'Choose a release to roll out.';
            return;
        }
        const missing = waves.findIndex(
            (w) => (w.selector === 'tag' && !w.tag.trim()) || (w.selector === 'devices' && !splitList(w.devices).length),
        );
        if (missing !== -1) {
            error = `Wave ${missing + 1} needs ${waves[missing].selector === 'tag' ? 'a tag' : 'at least one device'}.`;
            return;
        }

        submitting = true;
        error = null;
        try {
            const res = await createRollout({
                release_id: Number(releaseId),
                fleet: fleet.trim(),
                waves: waves.map(toSpec),
            });
            onCreated(res.rollout);
            open = false;
        } catch (err) {
            error = err instanceof Error ? err.message : 'The rollout could not be started.';
        } finally {
            submitting = false;
        }
    }
</script>

<Dialog bind:open>
    <DialogBackdrop />
    <DialogContent class="max-h-[calc(100dvh-2rem)] w-[min(46rem,calc(100vw-2rem))] grid-rows-[auto_minmax(0,1fr)]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>New rollout</DialogTitle>
                <DialogDescription>
                    Offers a release to a fleet one wave at a time. Each wave starts only after the one before it
                    passes its checks.
                </DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>

        <form onsubmit={submit} class="flex min-h-0 flex-col gap-4">
            <div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_12rem]">
                <Field>
                    <FieldLabel>Release</FieldLabel>
                    <Select value={releaseId} onValueChange={(v) => pickRelease(v as string | null)} items={releaseItems}>
                        <SelectTrigger class="justify-between font-mono">
                            <SelectValue placeholder="Choose a release" class="truncate" />
                        </SelectTrigger>
                        <SelectContent>
                            {#each releases as release (release.id)}
                                <SelectItem value={String(release.id)}>
                                    <span class="font-mono">v{release.version}</span>
                                    <span class="text-fg-muted">{release.platform} · {release.fleet || 'default'}</span>
                                </SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                </Field>
                <SuggestField bind:value={fleet} label="Fleet" suggestions={['default', ...fleets]} placeholder="default" />
            </div>

            <ol class="scroll-thin -mx-1 flex min-h-0 flex-col gap-3 overflow-y-auto px-1">
                {#each waves as wave, index (wave.key)}
                    {@const last = index === waves.length - 1}
                    <li class="panel flex flex-col gap-3 p-3">
                        <div class="flex items-center justify-between gap-3">
                            <h3 class="text-sm font-medium">Wave {index + 1}</h3>
                            <Button
                                data-variant="ghost"
                                data-size="sm"
                                aria-label={`Remove wave ${index + 1}`}
                                disabled={waves.length === 1}
                                onclick={() => removeWave(wave.key)}
                            >
                                <XIcon aria-hidden="true" />
                            </Button>
                        </div>

                        <div class="grid items-end gap-3 sm:grid-cols-[auto_minmax(0,1fr)_6rem]">
                            <Field>
                                <FieldLabel>Target</FieldLabel>
                                <SegmentedControl bind:value={wave.selector}>
                                    <SegmentedControlIndicator />
                                    <SegmentedControlItem value="tag">Tag</SegmentedControlItem>
                                    <SegmentedControlItem value="devices">Devices</SegmentedControlItem>
                                    <SegmentedControlItem value="rest" disabled={!last}>Rest of fleet</SegmentedControlItem>
                                </SegmentedControl>
                            </Field>
                            {#if wave.selector === 'tag'}
                                <SuggestField bind:value={wave.tag} label="Tag" suggestions={tagSuggestions} placeholder="canary" />
                            {:else if wave.selector === 'devices'}
                                <Field>
                                    <FieldLabel>Device names or IDs</FieldLabel>
                                    <Input bind:value={wave.devices} placeholder="bench, desk-1" class="font-mono" />
                                </Field>
                            {:else}
                                <p class="pb-2 text-xs text-fg-muted">Every device in the fleet not in an earlier wave.</p>
                            {/if}
                            <Field>
                                <FieldLabel>Soak</FieldLabel>
                                <Input bind:value={wave.soak} placeholder="none" class="font-mono" />
                            </Field>
                        </div>

                        <div class="grid items-end gap-3 sm:grid-cols-[auto_minmax(0,1fr)]">
                            <Field>
                                <FieldLabel>Checks</FieldLabel>
                                <ToggleGroup multiple bind:value={wave.checks} aria-label="Checks" class="flex-wrap">
                                    {#each checkOptions as option (option.value)}
                                        <Toggle value={option.value} data-size="sm" class="text-fg-muted data-pressed:text-fg">
                                            {option.label}
                                        </Toggle>
                                    {/each}
                                </ToggleGroup>
                            </Field>
                            <Field>
                                <FieldLabel>Expressions</FieldLabel>
                                <Input bind:value={wave.expressions} placeholder="error_logs <= baseline" class="font-mono" />
                            </Field>
                        </div>
                    </li>
                {/each}
            </ol>

            <div>
                <Button data-size="sm" onclick={addWave}>
                    <PlusIcon aria-hidden="true" />
                    Add wave
                </Button>
            </div>

            {#if error}
                <p role="alert" class="text-xs text-danger">{error}</p>
            {/if}

            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button type="submit" data-variant="solid" disabled={submitting || !releaseId} focusableWhenDisabled>
                    {submitting ? 'Starting…' : 'Start rollout'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
