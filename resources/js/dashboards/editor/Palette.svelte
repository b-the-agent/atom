<script lang="ts">
    import type { EditorState } from './editor.svelte';

    let { editor }: { editor: EditorState } = $props();

    const groups = $derived.by(() => {
        const byCategory = new Map<string, { type: string; label: string }[]>();
        for (const [type, def] of Object.entries(editor.kernel.components)) {
            if (!def.editor) {
                continue;
            }
            const list = byCategory.get(def.editor.category) ?? [];
            list.push({ type, label: def.editor.label });
            byCategory.set(def.editor.category, list);
        }
        return [...byCategory];
    });
</script>

<nav aria-label="Widgets" class="flex flex-col gap-4">
    {#each groups as [category, items] (category)}
        <section class="flex flex-col gap-1.5">
            <h3 class="text-xs text-fg-muted">{category}</h3>
            <div class="grid grid-cols-2 gap-1.5">
                {#each items as item (item.type)}
                    <button
                        type="button"
                        draggable="true"
                        class="cursor-grab rounded-md border border-line bg-raised px-2 py-1.5 text-start text-xs hover:border-line-strong hover:bg-hover"
                        title={editor.kernel.components[item.type].description}
                        ondragstart={(e) => {
                            e.dataTransfer?.setData('text/x-atom-type', item.type);
                            if (e.dataTransfer) {
                                e.dataTransfer.effectAllowed = 'copy';
                            }
                        }}
                        onclick={() => editor.add(item.type)}
                    >
                        {item.label}
                    </button>
                {/each}
            </div>
        </section>
    {/each}
</nav>
