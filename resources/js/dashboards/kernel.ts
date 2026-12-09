import { defineRegistry, type ComponentRegistry, type ComponentRenderer } from '@json-render/svelte';
import ElementScope from './ElementScope.svelte';
import { buildCatalog, catalogPrompt } from './catalog';
import type {
    ActionDef,
    ActionDefs,
    ActionHandler,
    ComponentDef,
    ComponentDefs,
    DashboardAPI,
    DashboardComponent,
    DashboardPlugin,
    ThemeDefs,
} from './types';
import { resolveTheme, type ThemeTokens } from './theme';

/**
 * Holds every registered component and action. Plugins register into it the
 * way Pi extensions register tools; it then builds the json-render catalog,
 * registry and agent prompt from whatever is registered.
 */
export class DashboardKernel {
    readonly components: ComponentDefs = {};
    readonly actions: ActionDefs = {};
    readonly rules: string[] = [];
    readonly themes: ThemeDefs = {};
    private views: Record<string, DashboardComponent> = {};
    private handlers: Record<string, ActionHandler> = {};

    use(plugin: DashboardPlugin): this {
        plugin(this.api);
        return this;
    }

    readonly api: DashboardAPI = {
        registerComponent: (type, { component, ...def }) => {
            this.components[type] = def as ComponentDef;
            this.views[type] = component;
        },
        registerComponents: (defs, components) => {
            for (const [type, def] of Object.entries(defs)) {
                const component = components[type];
                if (!component) {
                    throw new Error(`Dashboard component ${type} has a definition but no Svelte component.`);
                }
                this.api.registerComponent(type, { ...def, component });
            }
        },
        registerAction: (name, { handler, ...def }) => {
            this.actions[name] = def as ActionDef;
            this.handlers[name] = handler;
        },
        registerActions: (defs, handlers) => {
            for (const [name, def] of Object.entries(defs)) {
                const handler = handlers[name];
                if (!handler) {
                    throw new Error(`Dashboard action ${name} has a definition but no handler.`);
                }
                this.api.registerAction(name, { ...def, handler });
            }
        },
        registerTheme: (name, def) => {
            this.themes[name] = def;
        },
        registerThemes: (defs) => {
            Object.assign(this.themes, defs);
        },
        addPromptRule: (rule) => {
            this.rules.push(rule);
        },
    };

    catalog() {
        return buildCatalog(this.components, this.actions);
    }

    prompt(): string {
        return catalogPrompt(this.components, this.actions, this.rules, this.themes);
    }

    /** The tokens a spec's theme resolves to, over its preset. */
    theme(raw: unknown): ThemeTokens {
        return resolveTheme(raw, Object.fromEntries(Object.entries(this.themes).map(([k, d]) => [k, d.theme])));
    }

    /** Renders each element inside a [data-element][data-type] hook that a page's CSS can select. */
    registry(): ComponentRegistry {
        const base = defineRegistry(this.catalog(), { components: this.views }).registry;
        return Object.fromEntries(
            Object.entries(base).map(([type, inner]) => [
                type,
                ((anchor: unknown, props: Record<string, unknown>) =>
                    (ElementScope as unknown as (a: unknown, p: unknown) => unknown)(
                        anchor,
                        new Proxy(props, { get: (t, k) => (k === 'inner' ? inner : Reflect.get(t, k)) }),
                    )) as unknown as ComponentRenderer,
            ]),
        );
    }

    handler(name: string): ActionHandler | undefined {
        return this.handlers[name];
    }
}

const plugins = import.meta.glob<DashboardPlugin>('./plugins/*/index.ts', { eager: true, import: 'default' });

/** A kernel with every plugin under plugins/, in folder order. */
export function createKernel(): DashboardKernel {
    const kernel = new DashboardKernel();
    for (const path of Object.keys(plugins).sort()) {
        kernel.use(plugins[path]);
    }
    return kernel;
}

let shared: DashboardKernel | undefined;

export function dashboardKernel(): DashboardKernel {
    shared ??= createKernel();
    return shared;
}
