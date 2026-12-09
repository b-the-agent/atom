import type { UIElement } from '@json-render/core';
import { getContext, setContext } from 'svelte';
import type { DashboardKernel } from '../kernel';
import { newKey, parentOf, place, remove, setElement, within } from '../spec.svelte';
import type { Theme } from '../theme';
import type { Spec } from '../types';

export type DropWhere = 'before' | 'after' | 'inside';

const key = Symbol('atom-dashboard-editor');
const historyLimit = 100;

/**
 * The editor's document: the spec, its undo history, the selection and the
 * drop target while something is dragged. Every change, from a drag, the
 * inspector or the JSON tab, goes through commit so undo covers it.
 */
export class EditorState {
    spec = $state<Spec>() as Spec;
    selected = $state<string | null>(null);
    drop = $state<{ key: string; where: DropWhere } | null>(null);
    private past = $state<Spec[]>([]);
    private future = $state<Spec[]>([]);
    /** The spec as last saved, to tell whether there is anything to save. */
    saved = $state<string>('');

    constructor(
        readonly kernel: DashboardKernel,
        spec: Spec,
    ) {
        this.spec = spec;
        this.saved = JSON.stringify(spec);
    }

    get dirty(): boolean {
        return JSON.stringify(this.spec) !== this.saved;
    }

    get canUndo() {
        return this.past.length > 0;
    }

    get canRedo() {
        return this.future.length > 0;
    }

    commit(next: Spec) {
        this.past = [...this.past.slice(-historyLimit + 1), $state.snapshot(this.spec) as Spec];
        this.future = [];
        this.spec = next;
        if (this.selected && !next.elements[this.selected]) {
            this.selected = null;
        }
    }

    undo() {
        const prev = this.past.at(-1);
        if (prev) {
            this.future = [$state.snapshot(this.spec) as Spec, ...this.future];
            this.past = this.past.slice(0, -1);
            this.spec = prev;
        }
    }

    redo() {
        const [next, ...rest] = this.future;
        if (next) {
            this.past = [...this.past, $state.snapshot(this.spec) as Spec];
            this.future = rest;
            this.spec = next;
        }
    }

    markSaved() {
        this.saved = JSON.stringify(this.spec);
    }

    select(k: string | null) {
        this.selected = k;
    }

    isContainer(k: string): boolean {
        return Boolean(this.kernel.components[this.spec.elements[k]?.type]?.editor?.container);
    }

    /** Where a click-to-add goes: into the selected container, beside the selected widget, or at the end. */
    addTarget(): { parent: string; index: number } {
        const s = this.selected;
        if (s && this.isContainer(s)) {
            return { parent: s, index: this.spec.elements[s].children?.length ?? 0 };
        }
        const parent = s ? parentOf(this.spec, s) : undefined;
        if (s && parent) {
            return { parent, index: (this.spec.elements[parent].children ?? []).indexOf(s) + 1 };
        }
        return { parent: this.spec.root, index: this.spec.elements[this.spec.root].children?.length ?? 0 };
    }

    add(type: string, at = this.addTarget()) {
        const def = this.kernel.components[type];
        const k = newKey(this.spec, type);
        const element: UIElement = { type, props: { ...(def?.editor?.defaults ?? {}) }, children: [] };
        this.commit(place(this.spec, k, element, at.parent, at.index));
        this.selected = k;
    }

    /** Resolves a drop on `target` into a parent and index. */
    private resolve(target: string, where: DropWhere): { parent: string; index: number } | null {
        if (where === 'inside') {
            return { parent: target, index: this.spec.elements[target].children?.length ?? 0 };
        }
        const parent = parentOf(this.spec, target);
        if (!parent) {
            return null;
        }
        const index = (this.spec.elements[parent].children ?? []).indexOf(target);
        return { parent, index: where === 'before' ? index : index + 1 };
    }

    dropType(type: string, target: string, where: DropWhere) {
        const at = this.resolve(target, where);
        if (at) {
            this.add(type, at);
        }
    }

    dropKey(moving: string, target: string, where: DropWhere) {
        const at = this.resolve(target, where);
        if (!at || moving === this.spec.root || within(this.spec, at.parent, moving)) {
            return;
        }
        this.commit(place(this.spec, moving, undefined, at.parent, at.index));
    }

    removeSelected() {
        if (this.selected && this.selected !== this.spec.root) {
            this.commit(remove(this.spec, this.selected));
        }
    }

    shift(k: string, by: -1 | 1) {
        const parent = parentOf(this.spec, k);
        if (!parent) {
            return;
        }
        const index = (this.spec.elements[parent].children ?? []).indexOf(k) + by;
        if (index >= 0 && index < (this.spec.elements[parent].children?.length ?? 0)) {
            this.commit(place(this.spec, k, undefined, parent, by > 0 ? index + 1 : index));
        }
    }

    get theme(): Theme {
        return ((this.spec as Spec & { theme?: Theme }).theme ?? {}) as Theme;
    }

    /** Replaces the spec's theme; an empty one removes it. */
    setTheme(theme: Theme) {
        const next = structuredClone($state.snapshot(this.spec)) as Spec & { theme?: Theme };
        if (Object.keys(theme).length) {
            next.theme = theme;
        } else {
            delete next.theme;
        }
        this.commit(next);
    }

    update(k: string, element: UIElement) {
        this.commit(setElement(this.spec, k, element));
    }
}

export function setEditor(editor: EditorState) {
    setContext(key, editor);
}

export function getEditor(): EditorState | undefined {
    return getContext<EditorState | undefined>(key);
}
