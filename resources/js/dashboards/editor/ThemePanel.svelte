<script lang="ts">
    import { Button } from '@ui-sdk/svelte/button';
    import { Field, FieldDescription, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { themeSchema, type Theme, type ThemeColor } from '../theme';
    import type { EditorState } from './editor.svelte';

    let { editor }: { editor: EditorState } = $props();

    const theme = $derived(editor.theme);
    const resolved = $derived(editor.kernel.theme(theme));
    const presets = $derived(
        Object.entries(editor.kernel.themes).map(([value, d]) => ({ value, label: value, description: d.description })),
    );

    // The colors most pages change; the JSON tab and agents reach the rest.
    const colorFields: { key: ThemeColor; label: string }[] = [
        { key: 'accent', label: 'Accent' },
        { key: 'canvas', label: 'Page' },
        { key: 'surface', label: 'Cards and controls' },
        { key: 'line', label: 'Borders' },
        { key: 'fg', label: 'Text' },
    ];

    const choices = {
        font: ['sans', 'mono', 'serif', 'system'],
        density: ['compact', 'comfortable', 'spacious'],
        cards: ['outlined', 'filled', 'flat'],
    } as const;

    function set(change: Partial<Theme>) {
        const next = { ...theme, ...change } as Record<string, unknown>;
        for (const [k, v] of Object.entries(next)) {
            if (v === undefined || v === '') {
                delete next[k];
            }
        }
        editor.setTheme(next as Theme);
    }

    function setColor(key: ThemeColor, value: string) {
        const colors = { ...theme.colors, [key]: value.trim() || undefined };
        if (colors[key] && !themeSchema.shape.colors.safeParse({ [key]: colors[key] }).success) {
            return;
        }
        set({ colors: Object.values(colors).some(Boolean) ? colors : undefined });
    }
</script>

<div class="flex flex-col gap-4">
    <div>
        <h3 class="text-sm font-medium">Theme</h3>
        <p class="text-xs text-fg-muted">Styles every widget on this dashboard. Select a widget to edit it instead.</p>
    </div>

    <Field>
        <FieldLabel>Preset</FieldLabel>
        <Select
            value={theme.preset ?? 'atom'}
            items={presets}
            onValueChange={(next: string | null) => set({ preset: next === 'atom' ? undefined : (next ?? undefined) })}
        >
            <SelectTrigger class="justify-between"><SelectValue /></SelectTrigger>
            <SelectContent>
                {#each presets as p (p.value)}
                    <SelectItem value={p.value}>{p.label}</SelectItem>
                {/each}
            </SelectContent>
        </Select>
        <FieldDescription>{editor.kernel.themes[theme.preset ?? 'atom']?.description}</FieldDescription>
    </Field>

    {#each colorFields as f (f.key)}
        <Field>
            <FieldLabel>{f.label}</FieldLabel>
            <div class="flex items-center gap-2">
                <span
                    class="size-7 shrink-0 rounded-md border border-line"
                    style="background: {resolved.colors[f.key]}"
                    aria-hidden="true"
                ></span>
                <Input
                    class="font-mono text-xs"
                    placeholder={resolved.colors[f.key]}
                    value={theme.colors?.[f.key] ?? ''}
                    onchange={(e: Event) => setColor(f.key, (e.currentTarget as HTMLInputElement).value)}
                />
            </div>
        </Field>
    {/each}

    {#each Object.entries(choices) as [key, options] (key)}
        {@const items = options.map((o) => ({ value: o, label: o.charAt(0).toUpperCase() + o.slice(1) }))}
        <Field>
            <FieldLabel>{key === 'cards' ? 'Cards' : key.charAt(0).toUpperCase() + key.slice(1)}</FieldLabel>
            <Select
                value={resolved[key as keyof typeof choices]}
                {items}
                onValueChange={(next: string | null) => set({ [key]: next ?? undefined })}
            >
                <SelectTrigger class="justify-between"><SelectValue /></SelectTrigger>
                <SelectContent>
                    {#each items as item (item.value)}
                        <SelectItem value={item.value}>{item.label}</SelectItem>
                    {/each}
                </SelectContent>
            </Select>
        </Field>
    {/each}

    <Field>
        <FieldLabel>Corner radius</FieldLabel>
        <Input
            type="number"
            class="font-mono"
            min={0}
            max={24}
            value={String(resolved.radius)}
            onchange={(e: Event) => {
                const n = Number((e.currentTarget as HTMLInputElement).value);
                set({ radius: Number.isFinite(n) ? Math.min(Math.max(n, 0), 24) : undefined });
            }}
        />
    </Field>

    <Field>
        <FieldLabel>Custom CSS</FieldLabel>
        <Textarea
            autoResize
            rows={4}
            spellcheck="false"
            class="max-h-80 font-mono text-xs"
            placeholder={'[data-type="Card"] > * {\n  box-shadow: 0 0 24px var(--color-accent);\n}'}
            value={theme.css ?? ''}
            onchange={(e: Event) => set({ css: (e.currentTarget as HTMLTextAreaElement).value })}
        />
        <FieldDescription>
            Applies to this dashboard only. Select a widget with [data-element="key"] or [data-type="Card"].
        </FieldDescription>
    </Field>

    <Button data-variant="ghost" data-size="sm" disabled={!Object.keys(theme).length} onclick={() => editor.setTheme({})}>
        Reset to Atom
    </Button>
</div>
