<script lang="ts">
    import { Button } from '@ui-sdk/svelte/button';
    import {
        ColorPicker,
        ColorPickerInput,
        ColorPickerSwatches,
        ColorPickerSwatchItem,
    } from '@ui-sdk/svelte/color-picker';
    import { Input } from '@ui-sdk/svelte/input';
    import { Meter, MeterIndicator, MeterTrack } from '@ui-sdk/svelte/meter';
    import {
        NumberInput,
        NumberInputControl,
        NumberInputDecrement,
        NumberInputGroup,
        NumberInputIncrement,
    } from '@ui-sdk/svelte/number-input';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { Slider, SliderControl, SliderIndicator, SliderThumb, SliderTrack } from '@ui-sdk/svelte/slider';
    import { Switch, SwitchThumb } from '@ui-sdk/svelte/switch';
    import { toast } from '@ui-sdk/svelte/toast';
    import type { DeviceComponent } from '@/types/atom';

    interface Props {
        components: DeviceComponent[];
        variables: Record<string, unknown>;
        online: boolean;
        onCall: (name: string, arg: string) => Promise<string | undefined>;
        /** Just the controls, without the panel and heading, for a dashboard widget. */
        bare?: boolean;
    }

    let { components, variables, online, onCall, bare = false }: Props = $props();

    const colorPresets = ['#ffffff', '#ffb46b', '#ff0000', '#ff8800', '#ffff00', '#00ff00', '#00ffff', '#0000ff', '#ff00ff'];
    const binaryWords: Record<string, [string, string]> = {
        door: ['Open', 'Closed'],
        window: ['Open', 'Closed'],
        opening: ['Open', 'Closed'],
        motion: ['Motion', 'Clear'],
        occupancy: ['Occupied', 'Clear'],
        leak: ['Leak', 'Dry'],
        moisture: ['Wet', 'Dry'],
        smoke: ['Smoke', 'Clear'],
        vibration: ['Shaking', 'Still'],
        presence: ['Home', 'Away'],
        plug: ['Plugged in', 'Unplugged'],
        lock: ['Unlocked', 'Locked'],
    };

    // Values a slider or number shows while it is being dragged or typed, before the device confirms.
    let drafts = $state<Record<string, number>>({});
    let texts = $state<Record<string, string>>({});
    let busy = $state<Record<string, boolean>>({});

    function label(name: string): string {
        const words = name.replace(/[-_.]+/g, ' ').trim();
        return words.charAt(0).toUpperCase() + words.slice(1);
    }

    function read(c: DeviceComponent, role: string): unknown {
        const key = c.states?.[role];
        return key === undefined ? undefined : variables[key];
    }

    function num(c: DeviceComponent, role: string): number | undefined {
        const v = read(c, role);
        return typeof v === 'number' && Number.isFinite(v) ? v : undefined;
    }

    function bool(c: DeviceComponent, role: string): boolean {
        const v = read(c, role);
        return v === true || v === 1 || v === 'on' || v === 'true';
    }

    function text(c: DeviceComponent, role: string): string {
        const v = read(c, role);
        return v === undefined || v === null ? '' : String(v);
    }

    function attr(c: DeviceComponent, key: string): unknown {
        return c.attrs?.[key];
    }

    function numAttr(c: DeviceComponent, key: string, fallback: number): number {
        const v = attr(c, key);
        return typeof v === 'number' ? v : fallback;
    }

    function unit(c: DeviceComponent, key = 'unit'): string {
        const v = attr(c, key);
        return typeof v === 'string' ? v : '';
    }

    function format(value: number | undefined, u = '', digits = 1): string {
        if (value === undefined) {
            return '—';
        }
        const shown = Number.isInteger(value) ? String(value) : value.toFixed(digits);
        return u === '%' || u === '°' ? `${shown}${u}` : u ? `${shown} ${u}` : shown;
    }

    // The color state holds a packed 0xRRGGBB number; the picker and the function speak #rrggbb.
    function hex(c: DeviceComponent): string {
        const v = read(c, 'color');
        if (typeof v === 'number') {
            return `#${(v & 0xffffff).toString(16).padStart(6, '0')}`;
        }
        return typeof v === 'string' && v.startsWith('#') ? v : '#ffffff';
    }

    function draft(id: string, live: number | undefined, fallback: number): number {
        return drafts[id] ?? live ?? fallback;
    }

    // Controls never move themselves: they ask the device, and move when it reports the new state.
    async function call(c: DeviceComponent, arg: string, id = c.name): Promise<string | undefined> {
        if (!c.function) {
            return 'This part has no function.';
        }
        busy = { ...busy, [id]: true };
        const error = await onCall(c.function, arg);
        busy = { ...busy, [id]: false };
        if (error) {
            toast.error(`${label(c.name)}: ${error}`);
        }
        return error;
    }

    const draftTimers = new Map<string, ReturnType<typeof setTimeout>>();

    function hold(id: string, value: number) {
        clearTimeout(draftTimers.get(id));
        drafts = { ...drafts, [id]: value };
    }

    function release(id: string) {
        draftTimers.delete(id);
        const { [id]: _, ...rest } = drafts;
        drafts = rest;
    }

    // The device answers the call before it reports the new state, so a slider keeps showing where
    // it was dropped for a moment instead of jumping back; a refused value snaps back at once.
    async function commit(c: DeviceComponent, id: string, arg: string) {
        const error = await call(c, arg, id);
        if (error) {
            release(id);
        } else {
            draftTimers.set(
                id,
                setTimeout(() => release(id), 3000),
            );
        }
    }

    // A rejected number goes back to the device's value.
    let resets = $state<Record<string, number>>({});
    async function callOrReset(c: DeviceComponent, arg: string) {
        if (await call(c, arg)) {
            resets = { ...resets, [c.name]: (resets[c.name] ?? 0) + 1 };
        }
    }

    function kind(c: DeviceComponent): string {
        return typeof attr(c, 'kind') === 'string' ? String(attr(c, 'kind')) : 'text';
    }

    function hasRange(c: DeviceComponent): boolean {
        return typeof attr(c, 'min') === 'number' && typeof attr(c, 'max') === 'number';
    }

    const sorted = $derived(
        [...components].sort((a, b) => Number(a.type === 'state') - Number(b.type === 'state')),
    );
</script>

{#snippet range(c: DeviceComponent, role: string, opts: { min: number; max: number; step?: number; format: (n: number) => string; arg: (n: number) => string })}
    {@const id = `${c.name}:${role}`}
    {@const value = draft(id, num(c, role), opts.min)}
    <Slider
        {value}
        min={opts.min}
        max={opts.max}
        step={opts.step ?? 1}
        disabled={!online || !c.function}
        onValueChange={(next) => hold(id, next as number)}
        onValueCommit={(next) => commit(c, id, opts.arg(next as number))}
        class="flex-row items-center gap-3"
    >
        <SliderControl class="min-w-0 flex-1">
            <SliderTrack>
                <SliderIndicator />
                <SliderThumb aria-label={`${label(c.name)} ${role}`} />
            </SliderTrack>
        </SliderControl>
        <span class="w-12 shrink-0 text-end font-mono text-xs text-fg-muted tabular-nums">{opts.format(value)}</span>
    </Slider>
{/snippet}

{#snippet power(c: DeviceComponent)}
    <Switch
        checked={bool(c, 'power')}
        disabled={!online || !c.function}
        aria-label={`${label(c.name)} power`}
        onCheckedChange={(next, details) => {
            details.cancel();
            call(c, next ? 'on' : 'off');
        }}
    >
        <SwitchThumb />
    </Switch>
{/snippet}

{#snippet picker(c: DeviceComponent, role: string, options: string[], arg: (v: string) => string)}
    <Select
        value={text(c, role) || null}
        items={options.map((o) => ({ value: o, label: label(o) }))}
        disabled={!online || !c.function}
        onValueChange={(next, details) => {
            details.cancel();
            if (typeof next === 'string' && next !== text(c, role)) {
                call(c, arg(next));
            }
        }}
    >
        <SelectTrigger class="min-w-32 justify-between" aria-label={`${label(c.name)} ${role}`}>
            <SelectValue placeholder="Choose" />
        </SelectTrigger>
        <SelectContent>
            {#each options as option (option)}
                <SelectItem value={option}>{label(option)}</SelectItem>
            {/each}
        </SelectContent>
    </Select>
{/snippet}

{#snippet setText(c: DeviceComponent, placeholder: string)}
    {@const id = c.name}
    <form
        class="flex gap-2"
        onsubmit={(e) => {
            e.preventDefault();
            const value = (texts[id] ?? '').trim();
            if (value) {
                call(c, value).then((error) => {
                    if (!error) {
                        texts = { ...texts, [id]: '' };
                    }
                });
            }
        }}
    >
        <Input
            value={texts[id] ?? ''}
            oninput={(e: Event) => (texts = { ...texts, [id]: (e.currentTarget as HTMLInputElement).value })}
            {placeholder}
            disabled={!online}
            class="min-w-0 flex-1 font-mono"
            aria-label={label(c.name)}
        />
        <Button type="submit" disabled={!online || busy[id]}>Set</Button>
    </form>
{/snippet}

{#snippet list()}
    <ul>
        {#each sorted as c (`${c.type}:${c.name}`)}
            <li class={['flex flex-col gap-3', !bare && 'border-b border-line px-4 py-3 last:border-b-0']} data-component={c.type}>
                {#if c.type === 'switch'}
                    <div class="flex items-center justify-between gap-4">
                        <span>{label(c.name)}</span>
                        {@render power(c)}
                    </div>
                {:else if c.type === 'light' || c.type === 'fan'}
                    {@const role = c.type === 'light' ? 'brightness' : 'speed'}
                    <div class="flex items-center justify-between gap-4">
                        <span>{label(c.name)}</span>
                        {@render power(c)}
                    </div>
                    {@render range(c, role, {
                        min: 0,
                        max: 100,
                        format: (n) => `${Math.round(n)}%`,
                        arg: (n) => `${Math.round(n)}%`,
                    })}
                    {#if c.states?.color}
                        <ColorPicker
                            value={hex(c)}
                            space="srgb"
                            format="hex"
                            disabled={!online}
                            aria-label={`${label(c.name)} color`}
                            onValueCommit={(next) => call(c, next)}
                            class="flex flex-col gap-2"
                        >
                            <ColorPickerSwatches aria-label="Preset colors" class="w-full grid-cols-9">
                                {#each colorPresets as preset (preset)}
                                    <ColorPickerSwatchItem value={preset} />
                                {/each}
                            </ColorPickerSwatches>
                            <ColorPickerInput class="w-28 font-mono text-xs" />
                        </ColorPicker>
                    {/if}
                    {#if c.states?.effect && c.options?.length}
                        <div class="flex items-center justify-between gap-4">
                            <span class="text-fg-muted">Effect</span>
                            {@render picker(c, 'effect', c.options, (v) => v)}
                        </div>
                    {:else if c.type === 'fan' && c.options?.length}
                        <div class="flex gap-2">
                            {#each c.options as preset (preset)}
                                <Button disabled={!online} onclick={() => call(c, preset)}>{label(preset)}</Button>
                            {/each}
                        </div>
                    {/if}
                {:else if c.type === 'cover' || c.type === 'valve'}
                    {@const motion = text(c, 'motion')}
                    <div class="flex items-center justify-between gap-4">
                        <span>{label(c.name)}</span>
                        <span class="text-xs text-fg-muted">
                            {motion && motion !== 'stopped' ? label(motion) : num(c, 'position') === 0 ? 'Closed' : 'Open'}
                        </span>
                    </div>
                    {@render range(c, 'position', {
                        min: 0,
                        max: 100,
                        format: (n) => `${Math.round(n)}%`,
                        arg: (n) => String(Math.round(n)),
                    })}
                    <div class="flex gap-2">
                        <Button disabled={!online} onclick={() => call(c, 'open')}>Open</Button>
                        <Button disabled={!online} onclick={() => call(c, 'stop')}>Stop</Button>
                        <Button disabled={!online} onclick={() => call(c, 'close')}>Close</Button>
                    </div>
                {:else if c.type === 'servo'}
                    {@const min = numAttr(c, 'min', 0)}
                    {@const max = numAttr(c, 'max', 180)}
                    <div class="flex items-center justify-between gap-4">
                        <span>{label(c.name)}</span>
                        <div class="flex gap-2">
                            <Button disabled={!online} onclick={() => call(c, 'min')}>Min</Button>
                            <Button disabled={!online} onclick={() => call(c, 'center')}>Center</Button>
                            <Button disabled={!online} onclick={() => call(c, 'max')}>Max</Button>
                        </div>
                    </div>
                    {@render range(c, 'angle', {
                        min,
                        max,
                        format: (n) => `${Math.round(n)}°`,
                        arg: (n) => String(Math.round(n)),
                    })}
                {:else if c.type === 'thermostat'}
                    {@const step = numAttr(c, 'step', 0.5)}
                    {@const action = text(c, 'action')}
                    <div class="flex items-baseline justify-between gap-4">
                        <span>{label(c.name)}</span>
                        <span class="text-xs text-fg-muted">{action ? label(action) : '—'}</span>
                    </div>
                    <div class="flex items-baseline gap-2">
                        <span class="text-xl tabular-nums">{format(num(c, 'temperature'), '°')}</span>
                        <span class="text-fg-muted">now</span>
                    </div>
                    <div class="flex flex-wrap items-center justify-between gap-3">
                        {#key resets[c.name]}
                            <NumberInput
                                value={num(c, 'target') ?? null}
                                {step}
                                disabled={!online}
                                aria-label={`${label(c.name)} target`}
                                onValueCommit={(next) => {
                                    if (next !== null && next !== num(c, 'target')) {
                                        callOrReset(c, String(next));
                                    }
                                }}
                            >
                                <NumberInputGroup class="w-36">
                                    <NumberInputDecrement />
                                    <NumberInputControl class="text-center tabular-nums" />
                                    <NumberInputIncrement />
                                </NumberInputGroup>
                            </NumberInput>
                        {/key}
                        {@render picker(c, 'mode', c.options?.length ? c.options : ['off', 'heat', 'cool', 'auto'], (v) => v)}
                    </div>
                {:else if c.type === 'buzzer'}
                    {@const patterns = (c.options ?? ['beep']).filter((o) => o !== 'off')}
                    <div class="flex items-center justify-between gap-4">
                        <span>{label(c.name)}</span>
                        {#if bool(c, 'sounding')}
                            <span class="text-xs text-warn">Sounding</span>
                        {/if}
                    </div>
                    <div class="flex flex-wrap gap-2">
                        {#each patterns as pattern (pattern)}
                            <Button disabled={!online} onclick={() => call(c, pattern)}>{label(pattern)}</Button>
                        {/each}
                        <Button disabled={!online} onclick={() => call(c, 'off')}>Stop</Button>
                    </div>
                {:else if c.type === 'sensor'}
                    <div class="flex items-baseline justify-between gap-4">
                        <span>{label(c.name)}</span>
                        <span class="font-mono tabular-nums">
                            {num(c, 'value') === undefined && text(c, 'value')
                                ? text(c, 'value')
                                : format(num(c, 'value'), unit(c), 2)}
                        </span>
                    </div>
                {:else if c.type === 'binary_sensor'}
                    {@const words = binaryWords[String(attr(c, 'class') ?? '')] ?? ['On', 'Off']}
                    {@const active = bool(c, 'active')}
                    <div class="flex items-baseline justify-between gap-4">
                        <span>{label(c.name)}</span>
                        <span class={active ? 'text-warn' : 'text-fg-muted'}>{active ? words[0] : words[1]}</span>
                    </div>
                {:else if c.type === 'battery'}
                    {@const percent = num(c, 'percent')}
                    {@const low = bool(c, 'low')}
                    <div class="flex items-baseline justify-between gap-4">
                        <span>{label(c.name)}</span>
                        <span class="text-xs text-fg-muted tabular-nums">
                            {#if c.states?.charging && bool(c, 'charging')}Charging ·{/if}
                            {format(num(c, 'voltage'), 'V', 2)}
                        </span>
                    </div>
                    {#if percent !== undefined && percent >= 0}
                        <Meter value={percent} max={100} aria-label={`${label(c.name)} charge`} class="flex items-center gap-3">
                            <MeterTrack class="flex-1">
                                <MeterIndicator />
                            </MeterTrack>
                            <span class={['w-12 text-end font-mono text-xs tabular-nums', low ? 'text-danger' : 'text-fg-muted']}>
                                {percent}%
                            </span>
                        </Meter>
                    {:else}
                        <span class="text-xs text-fg-muted">No reading yet</span>
                    {/if}
                {:else if c.type === 'counter'}
                    {@const u = unit(c)}
                    <div class="flex items-baseline justify-between gap-4">
                        <span>{label(c.name)}</span>
                        <Button disabled={!online || !c.function} onclick={() => call(c, 'reset')}>Reset</Button>
                    </div>
                    <div class="flex items-baseline justify-between gap-4 font-mono tabular-nums">
                        <span>{format(num(c, 'total'), u, 2)}</span>
                        {#if c.states?.rate}
                            <span class="text-xs text-fg-muted">{format(num(c, 'rate'), unit(c, 'rate_unit'), 2)}</span>
                        {/if}
                    </div>
                {:else if c.type === 'trigger'}
                    {@const active = bool(c, 'active')}
                    <div class="flex items-baseline justify-between gap-4">
                        <span>{label(c.name)}</span>
                        <span class={active ? 'text-warn' : 'text-fg-muted'}>{active ? 'Triggered' : 'Waiting'}</span>
                    </div>
                {:else if c.type === 'state'}
                    {@const k = kind(c)}
                    {#if k === 'bool'}
                        <div class="flex items-center justify-between gap-4">
                            <span>{label(c.name)}</span>
                            <Switch
                                checked={bool(c, 'value')}
                                disabled={!online || !c.function}
                                aria-label={label(c.name)}
                                onCheckedChange={(next, details) => {
                                    details.cancel();
                                    call(c, next ? 'true' : 'false');
                                }}
                            >
                                <SwitchThumb />
                            </Switch>
                        </div>
                    {:else if k === 'choice'}
                        <div class="flex items-center justify-between gap-4">
                            <span>{label(c.name)}</span>
                            {@render picker(c, 'value', c.options ?? [], (v) => v)}
                        </div>
                    {:else if (k === 'int' || k === 'float') && hasRange(c)}
                        <span>{label(c.name)}</span>
                        {@render range(c, 'value', {
                            min: numAttr(c, 'min', 0),
                            max: numAttr(c, 'max', 100),
                            step: k === 'int' ? 1 : (numAttr(c, 'max', 100) - numAttr(c, 'min', 0)) / 100,
                            format: (n) => format(n, '', 2),
                            arg: (n) => (k === 'int' ? String(Math.round(n)) : String(Number(n.toFixed(3)))),
                        })}
                    {:else}
                        <div class="flex items-baseline justify-between gap-4">
                            <span>{label(c.name)}</span>
                            <span class="min-w-0 truncate font-mono text-xs text-fg-muted">{text(c, 'value') || '—'}</span>
                        </div>
                        {@render setText(c, k === 'text' ? 'New value' : 'A number')}
                    {/if}
                {:else}
                    <div class="flex items-baseline justify-between gap-4">
                        <span>{label(c.name)}</span>
                        <span class="font-mono text-xs text-fg-muted">{c.type}</span>
                    </div>
                {/if}
            </li>
        {/each}
    </ul>
{/snippet}

{#if bare}
    {@render list()}
{:else}
    <section aria-labelledby="controls-heading" class="panel">
        <div class="flex items-center justify-between gap-3 border-b border-line px-4 py-3">
            <h2 id="controls-heading" class="panel-title">Controls</h2>
            {#if !online}
                <span class="text-xs text-fg-muted">Offline, read only</span>
            {/if}
        </div>
        {@render list()}
    </section>
{/if}
