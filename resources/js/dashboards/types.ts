import type { Spec } from '@json-render/core';
import type { BaseComponentProps } from '@json-render/svelte';
import type { Component } from 'svelte';
import type { z } from 'zod';
import type { DeviceComponent } from '@/types/atom';
import type { Theme } from './theme';

export type { Spec };

/**
 * How the editor offers a component: its palette entry and the element a drop
 * creates. Components without it can still appear in specs an agent writes.
 */
export interface EditorMeta {
    label: string;
    category: string;
    /** Takes children, so the editor accepts drops into it. */
    container?: boolean;
    /** Props for a freshly dropped element. */
    defaults?: Record<string, unknown>;
}

/** A component's catalog entry: what an agent may generate and how the editor offers it. */
export interface ComponentDef {
    props: z.ZodObject;
    description: string;
    slots?: string[];
    events?: string[];
    editor?: EditorMeta;
}

export interface ActionDef {
    params: z.ZodObject;
    description: string;
}

export type ComponentDefs = Record<string, ComponentDef>;

/** A theme preset a spec names in theme.preset. */
export interface ThemeDef {
    description: string;
    theme: Omit<Theme, 'preset'>;
}

export type ThemeDefs = Record<string, ThemeDef>;
export type ActionDefs = Record<string, ActionDef>;

export type DashboardComponent = Component<BaseComponentProps<any>>;

export type ActionHandler = (params: Record<string, unknown>, ctx: ActionContext) => Promise<void>;

export interface ActionContext {
    source: DataSource;
    /** Writes json-render state, such as a result an element binds to. */
    setState: (path: string, value: unknown) => void;
    getState: (path: string) => unknown;
}

/** A device as a dashboard sees it. Public pages see only what the spec reaches. */
export interface DashboardDevice {
    id: number;
    name: string;
    online: boolean;
    components: DeviceComponent[];
    variables: Record<string, unknown>;
}

export interface VariableHistory {
    key: string;
    from: number;
    step: number;
    points: { t: number; v: number }[];
}

/**
 * Where a dashboard reads devices from and sends actions to: the team's API
 * and socket in the console, or the dashboard's public endpoints at /d/{slug}.
 */
export interface DataSource {
    readonly devices: Record<number, DashboardDevice>;
    readonly interactive: boolean;
    callFunction(device: number, fn: string, arg: string): Promise<string | undefined>;
    setVariable(device: number, variable: string, value: unknown): Promise<void>;
    history(device: number, key: string, hours: number): Promise<VariableHistory>;
    close(): void;
}

/**
 * What a plugin receives, like a Pi extension's `pi`. Registering a type or
 * action that exists replaces it, so a plugin can override core components.
 */
export interface DashboardAPI {
    registerComponent(type: string, def: ComponentDef & { component: DashboardComponent }): void;
    /** Registers a catalog.ts file's definitions with their Svelte components, by type. */
    registerComponents(defs: ComponentDefs, components: Record<string, DashboardComponent>): void;
    registerAction(name: string, def: ActionDef & { handler: ActionHandler }): void;
    registerActions(defs: ActionDefs, handlers: Record<string, ActionHandler>): void;
    registerTheme(name: string, def: ThemeDef): void;
    registerThemes(defs: ThemeDefs): void;
    /** Adds a rule to the prompt agents get, such as when to prefer a component. */
    addPromptRule(rule: string): void;
}

/**
 * A plugin module's default export. Core components and actions are plugins
 * too, under plugins/, so anything a plugin can do the core does the same way.
 */
export type DashboardPlugin = (atom: DashboardAPI) => void;
