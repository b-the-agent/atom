<script lang="ts">
    import type { StateStore } from '@json-render/core';
    import { JsonUIProvider, Renderer, type ComponentRegistry } from '@json-render/svelte';
    import { toast } from '@ui-sdk/svelte/toast';
    import { setDashboardSource } from './context';
    import { keyed } from './spec.svelte';
    import { scopeCSS, themeStyle } from './theme';
    import type { DashboardKernel } from './kernel';
    import type { DataSource, Spec } from './types';

    interface Props {
        spec: Spec | null;
        kernel: DashboardKernel;
        source: DataSource & { store: StateStore };
        /** The editor passes a registry that wraps each element in a selectable frame. */
        registry?: ComponentRegistry;
        /** Pad and round the themed area, as in the console; a public page themes the whole page instead. */
        framed?: boolean;
    }

    let { spec, kernel, source, registry, framed = true }: Props = $props();

    const theme = $derived(kernel.theme((spec as { theme?: unknown } | null)?.theme));
    const style = $derived(`${themeStyle(theme)}; font-family: var(--font-sans)`);

    // The page's own CSS, scoped to this view so it can't restyle the console around it.
    const scope = $props.id();
    $effect(() => {
        const css = scopeCSS(theme.css, `[data-dashboard="${scope}"]`);
        if (!css) {
            return;
        }
        const sheet = new CSSStyleSheet();
        sheet.replaceSync(css);
        document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
        return () => {
            document.adoptedStyleSheets = document.adoptedStyleSheets.filter((s) => s !== sheet);
        };
    });

    // svelte-ignore state_referenced_locally
    setDashboardSource(source);

    const fallbackRegistry = $derived(kernel.registry());
    const handlers = $derived(
        Object.fromEntries(
            Object.keys(kernel.actions).map((name) => [
                name,
                async (params: Record<string, unknown>) => {
                    try {
                        await kernel.handler(name)?.(params ?? {}, {
                            source,
                            setState: (path, value) => source.store.set(path, value),
                            getState: (path) => source.store.get(path),
                        });
                    } catch (err) {
                        toast.error(err instanceof Error ? err.message : `${name} failed`);
                    }
                },
            ]),
        ),
    );

    // Only relative paths and https links, so a spec can't run script through a link.
    function navigate(path: string) {
        if (/^\/(?!\/)/.test(path) || path.startsWith('https://')) {
            window.location.assign(path);
        }
    }
</script>

<!-- contain: paint clips the page's CSS to this box, so even fixed elements can't cover the console; the margin leaves room for shadows. -->
<div class={['bg-canvas text-fg [contain:paint] [overflow-clip-margin:1.5rem]', framed && 'rounded-lg p-4']} data-dashboard={scope} {style}>
    <JsonUIProvider store={source.store} {handlers} {navigate}>
        <Renderer spec={spec && keyed(spec)} registry={registry ?? fallbackRegistry} />
    </JsonUIProvider>
</div>
