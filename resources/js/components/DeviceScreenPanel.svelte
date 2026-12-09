<script lang="ts">
    import { Button } from '@ui-sdk/svelte/button';
    import { Checkbox, CheckboxIndicator } from '@ui-sdk/svelte/checkbox';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import { toast } from '@ui-sdk/svelte/toast';
    import { resetDeviceScreen, saveDeviceScreen } from '@/lib/api';
    import { formatRelativeTime } from '@/lib/format';
    import { ScreenRenderer, type DeviceScreen } from '@/lib/screen';

    interface Props {
        deviceId: number;
        screen: DeviceScreen;
        variables: Record<string, unknown>;
        online: boolean;
        onSaved: (screen: DeviceScreen) => void;
    }

    let { deviceId, screen, variables, online, onSaved }: Props = $props();

    let canvas = $state<HTMLCanvasElement | null>(null);
    let renderer = $state<ScreenRenderer | null>(null);
    let loadError = $state<string | null>(null);
    let warnings = $state<string[]>([]);
    let draft = $state('');
    let draftError = $state<string | null>(null);
    let editing = $state(false);
    let pin = $state(true);
    let saving = $state(false);
    let resetting = $state(false);
    let lastTap = $state<string | null>(null);
    let panelWidth = $state(0);

    const info = $derived(screen.info);
    // Small panels are drawn large enough to read, a CYD at twice its size where there is room.
    // Whole-number scales keep every panel pixel the same size; anything else smears the text.
    // The spec sits beside the preview when the panel leaves it 340px, and below it otherwise.
    const wide = $derived(panelWidth >= 2 * 340 + 32);
    const room = $derived(panelWidth - 32 - 18 - (wide ? 340 + 16 : 0));
    const scale = $derived(Math.max(1, Math.min(8, Math.floor(Math.min(640, room) / info.width))));
    const saved = $derived(JSON.stringify(screen.spec, null, 2));
    const dirty = $derived(editing && draft !== saved);
    const behind = $derived(screen.device_revision < screen.revision);

    $effect(() => {
        if (!editing) {
            draft = saved;
            pin = screen.pinned || screen.revision === 0;
        }
    });

    $effect(() => {
        const { width, height, depth, touch, keys, kind } = screen.info;
        let stopped = false;
        let made: ScreenRenderer | null = null;
        ScreenRenderer.create({ width, height, depth, touch, keys, kind }, screen.display)
            .then((r) => {
                if (stopped) return;
                made = r;
                renderer = r;
            })
            .catch((err) => {
                loadError = err instanceof Error ? err.message : 'The preview did not load.';
            });
        return () => {
            stopped = true;
            renderer = null;
            void made;
        };
    });

    // The editor previews what it holds as you type; otherwise the preview shows the saved spec.
    $effect(() => {
        if (!renderer) return;
        let spec: unknown = screen.spec;
        if (editing) {
            try {
                spec = JSON.parse(draft);
                draftError = null;
            } catch (err) {
                draftError = err instanceof Error ? err.message : 'Not valid JSON';
                return;
            }
        }
        loadError = renderer.load(spec);
        if (!loadError) {
            renderer.frame(performance.now());
            warnings = renderer.inspect().warnings ?? [];
        }
    });

    $effect(() => {
        renderer?.values($state.snapshot(variables));
    });

    $effect(() => {
        const r = renderer;
        const el = canvas;
        if (!r || !el) return;
        const ctx = el.getContext('2d');
        if (!ctx) return;
        const image = ctx.createImageData(r.info.width, r.info.height);
        let frame = 0;
        const draw = (now: number) => {
            r.frame(now);
            r.paint(image);
            ctx.putImageData(image, 0, 0);
            describe(r.sent());
            frame = requestAnimationFrame(draw);
        };
        frame = requestAnimationFrame(draw);
        return () => cancelAnimationFrame(frame);
    });

    function describe(sent: Record<string, unknown>[]) {
        for (const f of sent) {
            if (f.type === 'ui.event') lastTap = `${f.element} ${f.event} → sent to agents`;
            else if (f.type === 'ui.state') lastTap = `${f.path} = ${JSON.stringify(f.value)}`;
            else if (f.type === 'function.call') lastTap = `calls ${f.name}(${f.arg ?? ''}) on the device`;
            else if (f.type === 'variable.write') lastTap = `sets ${f.key} = ${JSON.stringify(f.value)} on the device`;
            else if (f.type === 'publish') lastTap = `publishes ${f.name}`;
        }
    }

    function pointer(event: PointerEvent, down: boolean) {
        if (!renderer || !canvas || !info.touch) return;
        const rect = canvas.getBoundingClientRect();
        const x = ((event.clientX - rect.left) / rect.width) * info.width;
        const y = ((event.clientY - rect.top) / rect.height) * info.height;
        if (down) canvas.setPointerCapture(event.pointerId);
        renderer.touch(x, y, down, performance.now());
    }

    function move(event: PointerEvent) {
        if (event.buttons) pointer(event, true);
    }

    async function save() {
        let spec: unknown;
        try {
            spec = JSON.parse(draft);
        } catch {
            return;
        }
        saving = true;
        try {
            const result = await saveDeviceScreen(deviceId, screen.display, { spec, pin });
            onSaved(result.screen);
            editing = false;
            if (result.device_error) {
                toast.error(`The device refused it: ${result.device_error}`);
            } else if (result.delivered) {
                toast.success(`Screen updated to revision ${result.screen.revision}`);
            } else {
                toast(`Saved; the device shows it when it reconnects`);
            }
        } catch (err) {
            toast.error(err instanceof Error ? err.message : 'The screen was not saved.');
        } finally {
            saving = false;
        }
    }

    async function reset() {
        resetting = true;
        try {
            await resetDeviceScreen(deviceId, screen.display);
            toast.success("The device shows its firmware's screen again");
        } catch (err) {
            toast.error(err instanceof Error ? err.message : 'The screen was not reset.');
        } finally {
            resetting = false;
        }
    }
</script>

<section class="panel" aria-label={`Screen ${screen.display}`} bind:clientWidth={panelWidth}>
    <header class="flex flex-wrap items-baseline gap-x-3 gap-y-1 border-b border-line px-4 py-3">
        <h3 class="panel-title">Screen <span class="font-mono text-fg-muted">{screen.display}</span></h3>
        <span class="font-mono text-xs text-fg-muted">
            {info.width}×{info.height} · {info.depth === 1 ? 'mono' : 'color'} · {info.touch
                ? 'touch'
                : info.keys
                  ? 'buttons'
                  : 'no input'}
        </span>
        <span class="ml-auto font-mono text-xs text-fg-muted">
            rev {screen.revision}{#if behind}&nbsp;· device at {screen.device_revision}{/if}{#if screen.pinned}&nbsp;· pinned{/if}
            · {formatRelativeTime(screen.updated_at)}
        </span>
    </header>

    <div class={['grid gap-4 p-4', wide && 'grid-cols-[auto_minmax(0,1fr)]']}>
        <div class="flex flex-col items-start gap-2">
            <div class="rounded-md border border-line bg-chrome p-2">
                <canvas
                    bind:this={canvas}
                    width={info.width}
                    height={info.height}
                    style:width="{info.width * scale}px"
                    style:height="{info.height * scale}px"
                    style:image-rendering={scale > 1 ? 'pixelated' : 'auto'}
                    class={['block max-w-none touch-none', info.touch && 'cursor-pointer']}
                    aria-label="Screen preview"
                    onpointerdown={(e) => pointer(e, true)}
                    onpointermove={move}
                    onpointerup={(e) => pointer(e, false)}
                    onpointercancel={(e) => pointer(e, false)}
                ></canvas>
            </div>
            {#if info.keys && renderer}
                <div class="flex gap-1">
                    <Button data-variant="outline" data-size="sm" onclick={() => renderer?.key('previous')}>Previous</Button>
                    <Button data-variant="outline" data-size="sm" onclick={() => renderer?.key('next')}>Next</Button>
                    <Button data-variant="outline" data-size="sm" onclick={() => renderer?.key('select')}>Select</Button>
                    <Button data-variant="outline" data-size="sm" onclick={() => renderer?.key('back')}>Back</Button>
                </div>
            {/if}
            <p class="max-w-[40ch] text-xs text-fg-muted">
                {#if lastTap}
                    Preview: <span class="font-mono">{lastTap}</span>
                {:else}
                    The preview runs the device's renderer with its live variables. Taps here stay in the browser.
                {/if}
            </p>
        </div>

        <div class="flex min-w-0 flex-col gap-3">
            {#if screen.error}
                <p role="alert" class="text-xs text-danger">The device reported: {screen.error}</p>
            {/if}
            {#if loadError}
                <p role="alert" class="text-xs text-danger">{loadError}</p>
            {/if}
            {#if warnings.length > 0}
                <ul class="flex flex-col gap-1 text-xs text-warn" aria-label="Layout warnings">
                    {#each warnings as warning (warning)}
                        <li class="font-mono">{warning}</li>
                    {/each}
                </ul>
            {/if}

            {#if editing}
                <Textarea
                    bind:value={draft}
                    rows={18}
                    class="font-mono text-xs"
                    spellcheck={false}
                    aria-label="Screen spec"
                />
                {#if draftError}
                    <p role="alert" class="text-xs text-danger">{draftError}</p>
                {/if}
                <label class="items-start text-sm">
                    <Checkbox bind:checked={pin} class="mt-0.5"><CheckboxIndicator /></Checkbox>
                    <span>
                        Keep after restarts
                        <span class="block text-xs text-fg-muted">
                            Atom sends this spec whenever the device connects, instead of the firmware's own.
                        </span>
                    </span>
                </label>
                <div class="flex flex-wrap gap-2">
                    <Button
                        data-variant="solid"
                        disabled={saving || !dirty || !!draftError || !!loadError || (!online && !pin)}
                        focusableWhenDisabled
                        onclick={() => void save()}
                    >
                        {online || pin ? 'Save to device' : 'Device offline'}
                    </Button>
                    <Button data-variant="ghost" onclick={() => (editing = false)}>Cancel</Button>
                </div>
            {:else}
                <pre class="max-h-[26rem] overflow-auto rounded-md border border-line bg-canvas p-3 font-mono text-xs">{saved}</pre>
                <div class="flex flex-wrap gap-2">
                    <Button data-variant="outline" onclick={() => (editing = true)}>Edit spec</Button>
                    {#if screen.revision > 0}
                        <Button data-variant="ghost" disabled={resetting} onclick={() => void reset()}>
                            Restore firmware screen
                        </Button>
                    {/if}
                </div>
                <p class="text-xs text-fg-muted">
                    Agents change this screen with the <span class="font-mono">set_device_screen</span> and
                    <span class="font-mono">patch_device_screen</span> MCP tools, and hear taps in its generative regions
                    through <span class="font-mono">wait_for_screen_events</span>.
                </p>
            {/if}
        </div>
    </div>
</section>
