import type { UIElement } from '@json-render/core';
import type { Spec } from './types';

export function emptySpec(): Spec {
    return { root: 'root', elements: { root: { type: 'Grid', props: { columns: 3, gap: 'md' }, children: [] } } };
}

export function isSpec(value: unknown): value is Spec {
    const s = value as Spec | null;
    return Boolean(s && typeof s.root === 'string' && s.elements && s.elements[s.root]);
}

export function parentOf(spec: Spec, key: string): string | undefined {
    return Object.keys(spec.elements).find((k) => spec.elements[k].children?.includes(key));
}

/** True when `key` is `ancestor` or sits anywhere under it. */
export function within(spec: Spec, key: string, ancestor: string): boolean {
    for (let k: string | undefined = key; k; k = parentOf(spec, k)) {
        if (k === ancestor) {
            return true;
        }
    }
    return false;
}

export function newKey(spec: Spec, type: string): string {
    const base = type.replace(/[A-Z]/g, (c, i) => (i ? '-' : '') + c.toLowerCase());
    for (let n = 1; ; n++) {
        const key = `${base}-${n}`;
        if (!spec.elements[key]) {
            return key;
        }
    }
}

/** Puts `key` under `parent` at `index`, taking it from wherever it was. */
export function place(spec: Spec, key: string, element: UIElement | undefined, parent: string, index: number): Spec {
    const next = structuredClone($state.snapshot(spec) as Spec);
    const from = parentOf(next, key);
    if (from) {
        const siblings = next.elements[from].children ?? [];
        const at = siblings.indexOf(key);
        siblings.splice(at, 1);
        if (from === parent && at < index) {
            index--;
        }
    }
    if (element) {
        next.elements[key] = structuredClone(element);
    }
    const target = next.elements[parent];
    target.children = [...(target.children ?? [])];
    target.children.splice(Math.max(0, Math.min(index, target.children.length)), 0, key);
    return next;
}

/** Removes an element and everything under it. */
export function remove(spec: Spec, key: string): Spec {
    const next = structuredClone($state.snapshot(spec) as Spec);
    const parent = parentOf(next, key);
    if (parent) {
        next.elements[parent].children = next.elements[parent].children?.filter((k) => k !== key);
    }
    const drop = (k: string) => {
        for (const child of next.elements[k]?.children ?? []) {
            drop(child);
        }
        delete next.elements[k];
    };
    drop(key);
    return next;
}

export function setProps(spec: Spec, key: string, props: Record<string, unknown>): Spec {
    const next = structuredClone($state.snapshot(spec) as Spec);
    next.elements[key].props = props;
    return next;
}

export function setElement(spec: Spec, key: string, element: UIElement): Spec {
    const next = structuredClone($state.snapshot(spec) as Spec);
    next.elements[key] = element;
    return next;
}

/**
 * The spec the editor renders: each element's props carry its key, so the
 * frame around it knows what it is selecting.
 */
export function keyed(spec: Spec): Spec {
    return {
        ...spec,
        elements: Object.fromEntries(
            Object.entries(spec.elements).map(([k, el]) => [k, { ...el, props: { ...el.props, __key: k } }]),
        ),
    };
}
