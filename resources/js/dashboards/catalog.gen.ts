// Writes the prompt agents use to build dashboards, from every plugin's
// catalog.ts, to handlers/dashboardcatalog/catalog.md, which the API serves
// for get_dashboard_catalog. Run it with `bun run dashboards:catalog` after
// changing a plugin's components or actions.
import { existsSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { catalogPrompt } from './catalog';
import type { ActionDefs, ComponentDefs, ThemeDefs } from './types';

const components: ComponentDefs = {};
const actions: ActionDefs = {};
const rules: string[] = [];
const themes: ThemeDefs = {};

const here = dirname(fileURLToPath(import.meta.url));
for (const plugin of readdirSync(join(here, 'plugins')).sort()) {
    const path = join(here, 'plugins', plugin, 'catalog.ts');
    if (!existsSync(path)) {
        continue;
    }
    const mod = (await import(path)) as {
        components?: ComponentDefs;
        actions?: ActionDefs;
        rules?: string[];
        themes?: ThemeDefs;
    };
    Object.assign(components, mod.components);
    Object.assign(actions, mod.actions);
    rules.push(...(mod.rules ?? []));
    Object.assign(themes, mod.themes);
}

const out = join(here, '../../../handlers/dashboardcatalog/catalog.md');
writeFileSync(out, catalogPrompt(components, actions, rules, themes) + '\n');
console.log(`wrote ${out}`);
