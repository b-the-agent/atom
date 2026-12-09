<script lang="ts">
    import type { StateStore } from '@json-render/core';
    import type { ComponentRegistry, ComponentRenderer } from '@json-render/svelte';
    import { Button } from '@ui-sdk/svelte/button';
    import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/svelte/tabs';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import DashboardView from '../DashboardView.svelte';
    import { isSpec, keyed } from '../spec.svelte';
    import type { DashboardDevice, DataSource, Spec } from '../types';
    import { setEditor, type EditorState } from './editor.svelte';
    import EditorFrame from './EditorFrame.svelte';
    import Inspector from './Inspector.svelte';
    import Palette from './Palette.svelte';

    interface Props {
        editor: EditorState;
        source: DataSource & { store: StateStore };
    }

    let { editor, source }: Props = $props();

    // svelte-ignore state_referenced_locally
    setEditor(editor);

    const devices = $derived(Object.values(source.devices) as DashboardDevice[]);
    $effect(() => {
        editor.devices = devices;
    });

    // Each type renders inside a frame that selects it, drags it and takes drops.
    const registry = $derived.by((): ComponentRegistry => {
        const base = editor.kernel.registry();
        return Object.fromEntries(
            Object.entries(base).map(([type, inner]) => [
                type,
                ((anchor: unknown, props: Record<string, unknown>) =>
                    (EditorFrame as unknown as (a: unknown, p: unknown) => unknown)(anchor, {
                        get element() {
                            return props.element;
                        },
                        get children() {
                            return props.children;
                        },
                        get emit() {
                            return props.emit;
                        },
                        get on() {
                            return props.on;
                        },
                        get bindings() {
                            return props.bindings;
                        },
                        get loading() {
                            return props.loading;
                        },
                        inner,
                    })) as unknown as ComponentRenderer,
            ]),
        );
    });

    const rendered = $derived(keyed(editor.spec));

    let json = $state('');
    let jsonError = $state<string | null>(null);
    let tab = $state<string | null>('visual');

    $effect(() => {
        if (tab === 'json') {
            json = JSON.stringify(editor.spec, null, 2);
            jsonError = null;
        }
    });

    function applyJson() {
        let parsed: unknown;
        try {
            parsed = JSON.parse(json);
        } catch (err) {
            jsonError = err instanceof Error ? err.message : 'Not valid JSON';
            return;
        }
        if (!isSpec(parsed)) {
            jsonError = 'A spec needs a root that names one of its elements.';
            return;
        }
        const result = editor.kernel.catalog().validate(parsed);
        jsonError = result.success ? null : `Applied with problems: ${result.error?.issues?.[0]?.message ?? 'see console'}`;
        editor.commit(parsed as Spec);
    }

    function keydown(event: KeyboardEvent) {
        const target = event.target as HTMLElement;
        if (target.closest('input, textarea, [contenteditable]')) {
            return;
        }
        const mod = event.metaKey || event.ctrlKey;
        if (mod && event.key.toLowerCase() === 'z') {
            event.preventDefault();
            if (event.shiftKey) {
                editor.redo();
            } else {
                editor.undo();
            }
        } else if ((event.key === 'Delete' || event.key === 'Backspace') && editor.selected) {
            event.preventDefault();
            editor.removeSelected();
        } else if (event.key === 'Escape') {
            editor.select(null);
        }
    }
</script>

<svelte:window onkeydown={keydown} />

<div class="grid gap-4 lg:grid-cols-[13rem_minmax(0,1fr)_18rem]">
    <aside class="panel h-fit p-3 lg:sticky lg:top-4 lg:max-h-[calc(100dvh-2rem)] lg:overflow-y-auto">
        <Palette {editor} {devices} />
    </aside>

    <Tabs bind:value={tab} class="min-w-0">
        <TabsList aria-label="Editor views">
            <TabsTab value="visual">Visual</TabsTab>
            <TabsTab value="json">JSON</TabsTab>
        </TabsList>
        <TabsPanel value="visual" class="pt-4">
            <!-- Edit mode: a click selects the widget instead of using it, so a device doesn't switch while you lay out. -->
            <div
                class="editor-canvas"
                role="presentation"
                onclickcapture={(e) => {
                    const target = e.target as HTMLElement;
                    if (!target.closest('.editor-frame')) {
                        editor.select(null);
                    }
                }}
            >
                <DashboardView spec={rendered} kernel={editor.kernel} {source} {registry} />
            </div>
        </TabsPanel>
        <TabsPanel value="json" class="flex flex-col gap-2 pt-4">
            <Textarea bind:value={json} rows={24} class="font-mono text-xs" spellcheck={false} />
            {#if jsonError}
                <p role="alert" class="text-xs text-danger">{jsonError}</p>
            {/if}
            <div class="flex justify-end">
                <Button data-variant="solid" onclick={applyJson}>Apply JSON</Button>
            </div>
        </TabsPanel>
    </Tabs>

    <aside class="panel h-fit p-4 lg:sticky lg:top-4 lg:max-h-[calc(100dvh-2rem)] lg:overflow-y-auto">
        <Inspector {editor} {devices} />
    </aside>
</div>

<style>
    /* Widgets show their real look but don't respond while editing. */
    .editor-canvas :global(.editor-frame > :not(.editor-tag):not(.editor-empty) button),
    .editor-canvas :global(.editor-frame [role='switch']),
    .editor-canvas :global(.editor-frame [role='slider']),
    .editor-canvas :global(.editor-frame input) {
        pointer-events: none;
    }
</style>
