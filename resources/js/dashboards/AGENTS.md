# Dashboards

Dashboards are json-render specs (`{root, elements, state}`) rendered by `@json-render/svelte`. Everything a spec can use comes from plugins, including the core components, so changing what dashboards can do means adding or editing a plugin.

## Plugins

A plugin is a folder under `plugins/` with:

- `catalog.ts`: the zod definitions only (`components`, optional `actions` and `rules`). No Svelte imports, because `catalog.gen.ts` imports it outside Vite.
- `index.ts`: `export default function (atom: DashboardAPI)`, which registers the definitions with their Svelte components and action handlers. The kernel loads every `plugins/*/index.ts` in folder order, and a later registration of the same type or action replaces the earlier one, so a plugin can override a core component.
- One Svelte file per component, taking `BaseComponentProps` (`props`, `children`, `emit`). Read devices and send actions through `dashboardSource()` from `context.ts`, never through the API directly, so the same component works in the console and on public `/d/{slug}` pages.

Give a component `editor` metadata to put it in the editor's palette. Mark a prop with `.meta({ editor: 'device' | 'component' | 'variable' | 'event' | 'field' })` to get a picker in the inspector; `event` suggests the event names the device has published, and `field` the keys of that event's JSON data. A palette entry's `hint` is the few words under its label.

After changing any `catalog.ts`, run `bun run dashboards:catalog` and commit `handlers/dashboardcatalog/catalog.md`; it is the prompt MCP agents read with `get_dashboard_catalog`.

## Styling

A dashboard's look comes from the spec's top-level `theme` (`theme.ts`): a preset plus color, font, radius, density and card overrides, which become the CSS variables every component reads. Restyle a page with one JSON Patch on `/theme`. Components use theme tokens (`bg-surface`, `text-fg-muted`, `var(--color-accent)`, `dashboard-card`, `gap()`/`space()` from `span.ts`) and never hard-code colors, so every widget follows the theme. Add presets with `atom.registerTheme` in a plugin; `plugins/themes/` ships the built-in ones.

`theme.css` is raw CSS for one page. `scopeCSS` in `theme.ts` puts every rule inside `@scope ([data-dashboard])`, so it never matches the console around the page, and `contain: paint` on the page keeps fixed elements inside it. Every element renders inside a `display: contents` `[data-element][data-type]` hook (`ElementScope.svelte`) for that CSS to select. Style components with Tailwind classes, not `<style>` blocks: Tailwind sits in a cascade layer that page CSS overrides, and a scoped `<style>` rule would beat it. The server (`checkThemeCSS`) and `scopeCSS` both refuse anything that loads a resource, such as `url()` or `@import`.

## What the server enforces

The server does not know component types; it walks the spec (`actions/dashboards.go`). Follow its conventions or published pages won't reach your device data:

- An object with a numeric `device` reaches that device; `component`, `variable` and `event` beside it say which component, variable or event. A public page gets the latest non-private publish of each event it names from that device, through `source.latestEvent`. An object with an `event` and no `device` shows that event from any source, such as the CLI or an app (`latestEvent(0, name)`).
- `{"$state": "/devices/{id}/variables/{key}"}` reads a variable.
- `atom.callFunction` and `atom.setVariable` need literal `device` and `function`/`variable`, and are refused under `watch`.

Public visitors only ever see the components and variables a spec reaches, and an interactive page only runs those functions. Never add a component that fetches device data some other way, and never render spec strings as HTML.
