<script lang="ts">
    import type { UIElement } from '@json-render/core';
    import type { ComponentRenderer } from '@json-render/svelte';
    import type { ComponentProps } from 'svelte';
    import { spanStyle } from '../plugins/layout/span';
    import { getEditor, type DropWhere } from './editor.svelte';

    let {
        element,
        children,
        emit,
        on,
        bindings,
        loading,
        inner: Inner,
    }: ComponentProps<ComponentRenderer> & { inner: ComponentRenderer } = $props();

    const editor = getEditor()!;
    const key = $derived(String((element as UIElement).props.__key ?? ''));
    const def = $derived(editor.kernel.components[element.type]);
    const container = $derived(Boolean(def?.editor?.container));
    const isRoot = $derived(key === editor.spec.root);
    const empty = $derived(!(editor.spec.elements[key]?.children?.length));
    let frame: HTMLElement;

    // Siblings in a multi-column grid or a row sit side by side, so drop before or after by x there.
    function horizontal(): boolean {
        const parent = frame.parentElement;
        if (!parent) {
            return false;
        }
        const style = getComputedStyle(parent);
        if (style.display.includes('grid')) {
            return style.gridTemplateColumns.trim().split(/\s+/).length > 1;
        }
        return style.display.includes('flex') && style.flexDirection.startsWith('row');
    }

    function where(event: DragEvent): DropWhere {
        if (isRoot) {
            return 'inside';
        }
        const rect = frame.getBoundingClientRect();
        const across = horizontal();
        const offset = across ? event.clientX - rect.left : event.clientY - rect.top;
        const size = across ? rect.width : rect.height;
        if (container && offset > 16 && offset < size - 16) {
            return 'inside';
        }
        return offset < size / 2 ? 'before' : 'after';
    }

    function dragstart(event: DragEvent) {
        if (isRoot) {
            return;
        }
        event.stopPropagation();
        event.dataTransfer?.setData('text/x-atom-key', key);
        if (event.dataTransfer) {
            event.dataTransfer.effectAllowed = 'move';
        }
    }

    function dragover(event: DragEvent) {
        const types = event.dataTransfer?.types ?? [];
        if (!types.includes('text/x-atom-key') && !types.includes('text/x-atom-type')) {
            return;
        }
        event.preventDefault();
        event.stopPropagation();
        editor.drop = { key, where: where(event) };
    }

    function drop(event: DragEvent) {
        event.preventDefault();
        event.stopPropagation();
        const target = editor.drop;
        editor.drop = null;
        if (!target || !event.dataTransfer) {
            return;
        }
        const type = event.dataTransfer.getData('text/x-atom-type');
        const moving = event.dataTransfer.getData('text/x-atom-key');
        if (type) {
            editor.dropType(type, target.key, target.where);
        } else if (moving) {
            editor.dropKey(moving, target.key, target.where);
        }
    }
</script>

<div
    bind:this={frame}
    class="editor-frame"
    class:editor-root={isRoot}
    data-selected={editor.selected === key || undefined}
    data-drop={editor.drop?.key === key ? editor.drop.where : undefined}
    style={spanStyle(element.props.span)}
    draggable={!isRoot}
    role="button"
    tabindex="0"
    aria-label={`${def?.editor?.label ?? element.type} ${key}`}
    ondragstart={dragstart}
    ondragover={dragover}
    ondrop={drop}
    ondragend={() => (editor.drop = null)}
    onclick={(event) => {
        event.stopPropagation();
        editor.select(key);
    }}
    onkeydown={(event) => {
        if (event.target === frame && (event.key === 'Enter' || event.key === ' ')) {
            event.preventDefault();
            editor.select(key);
        }
    }}
>
    {#if !isRoot}
        <span class="editor-tag">{def?.editor?.label ?? element.type}</span>
    {/if}
    <Inner {element} {children} {emit} {on} {bindings} {loading} />
    {#if container && empty}
        <div class="editor-empty">Drop widgets here</div>
    {/if}
</div>

<style>
    .editor-frame {
        position: relative;
        min-width: 0;
        border-radius: var(--radius-md, 0.5rem);
        outline: 1px dashed transparent;
        outline-offset: 3px;
        cursor: grab;
    }
    .editor-frame:not(.editor-root):hover {
        outline-color: var(--color-line-strong, var(--color-line));
    }
    .editor-frame[data-selected] {
        outline: 1px solid var(--color-fg);
    }
    .editor-frame[data-drop='inside'] {
        outline: 1px solid var(--color-fg-muted);
        background: color-mix(in oklab, var(--color-fg) 4%, transparent);
    }
    .editor-frame[data-drop='before']::before,
    .editor-frame[data-drop='after']::after {
        content: '';
        position: absolute;
        inset-inline: 0;
        height: 2px;
        background: var(--color-fg);
        z-index: 5;
    }
    .editor-frame[data-drop='before']::before {
        top: -6px;
    }
    .editor-frame[data-drop='after']::after {
        bottom: -6px;
    }
    .editor-tag {
        /* On the outline's top edge at the right, where it covers neither a card's title nor a value. */
        position: absolute;
        top: -3px;
        right: 0.5rem;
        transform: translateY(-50%);
        z-index: 4;
        display: none;
        padding: 0 0.375rem;
        border-radius: 0.25rem;
        background: var(--color-fg);
        color: var(--color-canvas);
        font-size: 0.625rem;
        line-height: 1.1rem;
    }
    .editor-frame[data-selected] > .editor-tag {
        display: block;
    }
    .editor-empty {
        margin-top: 0.5rem;
        padding: 1.5rem 0.75rem;
        border: 1px dashed var(--color-line);
        border-radius: var(--radius-md, 0.5rem);
        color: var(--color-fg-muted);
        font-size: 0.75rem;
        text-align: center;
    }
</style>
