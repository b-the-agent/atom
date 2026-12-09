import type { UIElement } from '@json-render/core';
import { getContext, setContext } from 'svelte';
import type { DashboardKernel } from '../kernel';
import { onOff } from '../plugins/atom/state';
import { newKey, parentOf, place, remove, setElement, within } from '../spec.svelte';
import type { Theme } from '../theme';
import type { DashboardDevice, Spec } from '../types';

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
    /** The device last picked in the inspector, for the next widget. */
    lastDevice: number | null = null;
    /** The team's devices, which Editor keeps current, for what a new widget shows. */
    devices: DashboardDevice[] = [];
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

    /** The device a new device widget starts on: the one its neighbours use, else the last one picked. */
    private deviceNear(parent: string): unknown {
        for (let k: string | undefined = parent; k; k = parentOf(this.spec, k)) {
            for (const child of [k, ...(this.spec.elements[k]?.children ?? [])]) {
                const device = this.spec.elements[child]?.props.device;
                if (typeof device === 'number') {
                    return device;
                }
            }
        }
        return this.lastDevice ?? undefined;
    }

    add(type: string, at = this.addTarget()) {
        const def = this.kernel.components[type];
        const k = newKey(this.spec, type);
        const props: Record<string, unknown> = { ...(def?.editor?.defaults ?? {}) };
        if (def && 'device' in def.props.shape) {
            const device = this.devices.find((d) => d.id === this.deviceNear(at.parent));
            if (device) {
                Object.assign(props, { device: device.id }, guessProps(type, device));
            }
        }
        const element: UIElement = { type, props, children: [] };
        this.commit(place(this.spec, k, element, at.parent, at.index));
        this.selected = k;
    }

    /**
     * Adds a card for a whole device: its status, a control for each part it
     * announces, an on/off tile for each switch-like variable and its other
     * readings, so one click shows what the device page shows.
     */
    addDevice(device: DashboardDevice) {
        // A device card sits on the page itself, after the card the selection is in, never inside it.
        const root = this.spec.root;
        let top = this.selected ?? undefined;
        while (top && parentOf(this.spec, top) !== root) {
            top = parentOf(this.spec, top);
        }
        const children = this.spec.elements[root].children ?? [];
        const at = { parent: root, index: top ? children.indexOf(top) + 1 : children.length };

        const covered = new Set(device.components.flatMap((c) => Object.values(c.states ?? {})));
        const vars = Object.entries(device.variables).filter(([key]) => !covered.has(key));
        const hasSwitch = vars.some(([, v]) => typeof v === 'boolean');
        const tap = device.functions?.includes('toggle')
            ? { press: { action: 'atom.callFunction', params: { device: device.id, function: 'toggle', arg: '' } } }
            : undefined;

        let spec = this.spec;
        const put = (type: string, props: Record<string, unknown>, parent: string, extra: Partial<UIElement> = {}) => {
            const k = newKey(spec, type);
            spec = place(
                spec,
                k,
                { type, props, children: [], ...extra },
                parent,
                spec.elements[parent].children?.length ?? 0,
            );
            return k;
        };
        const card = newKey(spec, 'Card');
        // The status row already names the device, so the card needs no title.
        spec = place(spec, card, { type: 'Card', props: {}, children: [] }, at.parent, at.index);
        put('DeviceStatus', { device: device.id }, card);
        for (const c of device.components) {
            put('DeviceControl', { device: device.id, component: c.name }, card);
        }
        for (const [key, value] of vars) {
            if (typeof value === 'boolean') {
                const label = key.replace(/[_-]+/g, ' ').replace(/^./, (c) => c.toUpperCase());
                put('DeviceState', { device: device.id, variable: key, label }, card, tap ? { on: tap } : {});
            }
        }
        // A text twin of a switch, such as state "on" beside is_on, adds nothing.
        const readings = vars.filter(
            ([, v]) => typeof v === 'number' || (typeof v === 'string' && !(hasSwitch && onOff(v) !== undefined)),
        );
        if (readings.length) {
            const grid = put('Grid', { columns: 2, gap: 'md' }, card);
            for (const [key] of readings) {
                put('DeviceValue', { device: device.id, variable: key }, grid);
            }
        }
        this.commit(spec);
        this.selected = card;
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

/** What a device widget shows of a device it starts on: its first part, switch or number. */
export function guessProps(type: string, d: DashboardDevice): Record<string, unknown> {
    const vars = Object.entries(d.variables);
    const pick = (test: (v: unknown) => boolean) => vars.find(([, v]) => test(v))?.[0];
    switch (type) {
        case 'DeviceControl':
            return d.components[0] ? { component: d.components[0].name } : {};
        case 'DeviceState': {
            const key = pick((v) => typeof v === 'boolean') ?? pick((v) => onOff(v) !== undefined);
            return key ? { variable: key } : {};
        }
        case 'DeviceValue':
        case 'DeviceChart': {
            const key = pick((v) => typeof v === 'number');
            return key ? { variable: key } : {};
        }
        default:
            return {};
    }
}

export function setEditor(editor: EditorState) {
    setContext(key, editor);
}

export function getEditor(): EditorState | undefined {
    return getContext<EditorState | undefined>(key);
}
