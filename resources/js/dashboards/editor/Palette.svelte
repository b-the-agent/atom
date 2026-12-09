<script lang="ts">
    import PlusIcon from '@lucide/svelte/icons/plus';
    import type { DashboardDevice } from '../types';
    import type { EditorState } from './editor.svelte';

    let { editor, devices }: { editor: EditorState; devices: DashboardDevice[] } = $props();

    const groups = $derived.by(() => {
        const byCategory = new Map<string, { type: string; label: string; hint?: string }[]>();
        for (const [type, def] of Object.entries(editor.kernel.components)) {
            if (!def.editor) {
                continue;
            }
            const list = byCategory.get(def.editor.category) ?? [];
            list.push({ type, label: def.editor.label, hint: def.editor.hint });
            byCategory.set(def.editor.category, list);
        }
        return [...byCategory];
    });

    const item =
        'flex w-full cursor-grab flex-col items-start rounded-md border border-line bg-raised px-2.5 py-1.5 text-start hover:border-line-strong hover:bg-hover';
</script>

<nav aria-label="Widgets" class="flex flex-col gap-5">
    {#if devices.length}
        <section class="flex flex-col gap-1.5">
            <h3 class="text-xs text-fg-muted">Add a device card</h3>
            {#each devices as device (device.id)}
                <button
                    type="button"
                    class="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-start text-xs hover:bg-hover"
                    title={`Adds a card with ${device.name}'s status, controls and readings`}
                    onclick={() => editor.addDevice(device)}
                >
                    <span class={['size-1.5 shrink-0 rounded-full', device.online ? 'bg-signal' : 'bg-fg-subtle']}></span>
                    <span class="min-w-0 flex-1 truncate">{device.name}</span>
                    <PlusIcon class="size-3.5 text-fg-muted" aria-hidden="true" />
                </button>
            {/each}
        </section>
    {/if}
    {#each groups as [category, items] (category)}
        <section class="flex flex-col gap-1.5">
            <h3 class="text-xs text-fg-muted">{category}</h3>
            {#each items as entry (entry.type)}
                <button
                    type="button"
                    draggable="true"
                    class={item}
                    title={editor.kernel.components[entry.type].description}
                    ondragstart={(e) => {
                        e.dataTransfer?.setData('text/x-atom-type', entry.type);
                        if (e.dataTransfer) {
                            e.dataTransfer.effectAllowed = 'copy';
                        }
                    }}
                    onclick={() => editor.add(entry.type)}
                >
                    <span class="text-xs">{entry.label}</span>
                    {#if entry.hint}<span class="text-[0.6875rem] leading-tight text-fg-muted">{entry.hint}</span>{/if}
                </button>
            {/each}
        </section>
    {/each}
</nav>
