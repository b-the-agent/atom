<script lang="ts">
    import type { ActionBinding, UIElement } from '@json-render/core';
    import ArrowDownIcon from '@lucide/svelte/icons/arrow-down';
    import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';
    import Trash2Icon from '@lucide/svelte/icons/trash-2';
    import { Button } from '@ui-sdk/svelte/button';
    import { Field, FieldDescription, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { Switch, SwitchThumb } from '@ui-sdk/svelte/switch';
    import { Textarea } from '@ui-sdk/svelte/textarea';
    import { z } from 'zod';
    import type { DashboardDevice } from '../types';
    import type { EditorState } from './editor.svelte';

    interface Props {
        editor: EditorState;
        devices: DashboardDevice[];
    }

    let { editor, devices }: Props = $props();

    type PropField = {
        name: string;
        type?: string;
        enum?: string[];
        editor?: string;
        description?: string;
        minimum?: number;
        maximum?: number;
        required: boolean;
    };

    const key = $derived(editor.selected);
    const element = $derived(key ? editor.spec.elements[key] : undefined);
    const def = $derived(element ? editor.kernel.components[element.type] : undefined);
    const fields = $derived.by((): PropField[] => {
        if (!def) {
            return [];
        }
        const schema = z.toJSONSchema(def.props, { unrepresentable: 'any' }) as {
            properties?: Record<string, Omit<PropField, 'name' | 'required'>>;
            required?: string[];
        };
        return Object.entries(schema.properties ?? {}).map(([name, p]) => ({
            ...p,
            name,
            required: schema.required?.includes(name) ?? false,
        }));
    });
    const device = $derived(devices.find((d) => d.id === element?.props.device));

    function label(name: string): string {
        const words = name.replace(/([A-Z])/g, ' $1').toLowerCase();
        return words.charAt(0).toUpperCase() + words.slice(1);
    }

    function isExpression(value: unknown): boolean {
        return Boolean(value && typeof value === 'object');
    }

    function set(name: string, value: unknown) {
        if (!key || !element) {
            return;
        }
        const props = { ...element.props };
        if (value === undefined || value === '') {
            delete props[name];
        } else {
            props[name] = value;
        }
        // Changing the device clears what belonged to the old one.
        if (name === 'device') {
            delete props.component;
            delete props.variable;
        }
        editor.update(key, { ...element, props } as UIElement);
    }

    function options(field: PropField): { value: string; label: string }[] {
        switch (field.editor) {
            case 'device':
                return devices.map((d) => ({ value: String(d.id), label: d.name }));
            case 'component':
                return (device?.components ?? []).map((c) => ({ value: c.name, label: `${c.name} (${c.type})` }));
            case 'variable':
                return Object.keys(device?.variables ?? {}).map((k) => ({ value: k, label: k }));
            default:
                return (field.enum ?? []).map((v) => ({ value: v, label: v }));
        }
    }

    // Each event takes one atom.callFunction binding here; the JSON tab edits anything richer.
    function binding(event: string): ActionBinding | undefined {
        const b = element?.on?.[event];
        return Array.isArray(b) ? b[0] : b;
    }

    function setBinding(event: string, params: Record<string, unknown> | null) {
        if (!key || !element) {
            return;
        }
        const on = { ...(element.on ?? {}) };
        if (params) {
            on[event] = { action: 'atom.callFunction', params };
        } else {
            delete on[event];
        }
        editor.update(key, { ...element, on } as UIElement);
    }

    function functionsOf(id: unknown): string[] {
        const d = devices.find((x) => x.id === id);
        return [...new Set((d?.components ?? []).map((c) => c.function).filter((f): f is string => Boolean(f)))];
    }
</script>

{#if !element || !key}
    <p class="text-xs text-fg-muted">Select a widget to change it, or drag one in from the left.</p>
{:else}
    <div class="flex flex-col gap-4">
        <div class="flex items-center justify-between gap-2">
            <div class="min-w-0">
                <h3 class="text-sm font-medium">{def?.editor?.label ?? element.type}</h3>
                <p class="truncate font-mono text-xs text-fg-muted">{key}</p>
            </div>
            {#if key !== editor.spec.root}
                <div class="flex gap-1">
                    <Button data-variant="ghost" data-size="sm" aria-label="Move earlier" onclick={() => editor.shift(key, -1)}>
                        <ArrowUpIcon aria-hidden="true" />
                    </Button>
                    <Button data-variant="ghost" data-size="sm" aria-label="Move later" onclick={() => editor.shift(key, 1)}>
                        <ArrowDownIcon aria-hidden="true" />
                    </Button>
                    <Button data-variant="ghost" data-size="sm" aria-label="Delete widget" onclick={() => editor.removeSelected()}>
                        <Trash2Icon aria-hidden="true" />
                    </Button>
                </div>
            {/if}
        </div>

        {#if !def}
            <p class="text-xs text-fg-muted">No plugin registers {element.type}. Edit it in the JSON tab.</p>
        {/if}

        {#each fields as field (field.name)}
            {@const value = element.props[field.name]}
            <Field>
                <FieldLabel>{label(field.name)}{field.required ? '' : ' (optional)'}</FieldLabel>
                {#if isExpression(value) || (!field.type && !field.enum && !field.editor)}
                    <Textarea
                        rows={2}
                        class="font-mono text-xs"
                        value={value === undefined ? '' : JSON.stringify(value)}
                        onchange={(e: Event) => {
                            const text = (e.currentTarget as HTMLTextAreaElement).value.trim();
                            try {
                                set(field.name, text ? JSON.parse(text) : undefined);
                            } catch {
                                set(field.name, text);
                            }
                        }}
                    />
                {:else if field.editor || field.enum}
                    {@const items = options(field)}
                    <Select
                        value={value === undefined ? null : String(value)}
                        {items}
                        onValueChange={(next: string | null) =>
                            set(field.name, field.editor === 'device' && next ? Number(next) : (next ?? undefined))}
                    >
                        <SelectTrigger class="justify-between">
                            <SelectValue placeholder={items.length ? 'Choose' : 'Nothing to choose yet'} />
                        </SelectTrigger>
                        <SelectContent>
                            {#each items as item (item.value)}
                                <SelectItem value={item.value}>{item.label}</SelectItem>
                            {/each}
                        </SelectContent>
                    </Select>
                {:else if field.type === 'boolean'}
                    <Switch checked={Boolean(value)} onCheckedChange={(next: boolean) => set(field.name, next)}>
                        <SwitchThumb />
                    </Switch>
                {:else if field.type === 'integer' || field.type === 'number'}
                    <Input
                        type="number"
                        class="font-mono"
                        min={field.minimum}
                        max={field.maximum}
                        value={value === undefined ? '' : String(value)}
                        onchange={(e: Event) => {
                            const text = (e.currentTarget as HTMLInputElement).value;
                            set(field.name, text === '' ? undefined : Number(text));
                        }}
                    />
                {:else}
                    <Input
                        value={typeof value === 'string' ? value : ''}
                        onchange={(e: Event) => set(field.name, (e.currentTarget as HTMLInputElement).value)}
                    />
                {/if}
                {#if field.description}
                    <FieldDescription>{field.description}</FieldDescription>
                {/if}
            </Field>
        {/each}

        {#each def?.events ?? [] as event (event)}
            {@const b = binding(event)}
            {@const params = (b?.params ?? {}) as Record<string, unknown>}
            <fieldset class="flex flex-col gap-3 border-t border-line pt-4">
                <legend class="text-sm font-medium">On {event}</legend>
                {#if b && b.action !== 'atom.callFunction'}
                    <p class="text-xs text-fg-muted">Runs {b.action}. Edit it in the JSON tab.</p>
                {:else}
                    {@const deviceItems = devices.map((d) => ({ value: String(d.id), label: d.name }))}
                    <Field>
                        <FieldLabel>Call a function on</FieldLabel>
                        <Select
                            value={params.device ? String(params.device) : null}
                            items={deviceItems}
                            onValueChange={(next: string | null) =>
                                setBinding(event, next ? { device: Number(next), function: '', arg: '' } : null)}
                        >
                            <SelectTrigger class="justify-between">
                                <SelectValue placeholder="Nothing" />
                            </SelectTrigger>
                            <SelectContent>
                                {#each deviceItems as item (item.value)}
                                    <SelectItem value={item.value}>{item.label}</SelectItem>
                                {/each}
                            </SelectContent>
                        </Select>
                    </Field>
                    {#if params.device}
                        <Field>
                            <FieldLabel>Function</FieldLabel>
                            <Input
                                class="font-mono"
                                list={`functions-${key}`}
                                value={String(params.function ?? '')}
                                onchange={(e: Event) =>
                                    setBinding(event, { ...params, function: (e.currentTarget as HTMLInputElement).value })}
                            />
                            <datalist id={`functions-${key}`}>
                                {#each functionsOf(params.device) as fn (fn)}<option value={fn}></option>{/each}
                            </datalist>
                        </Field>
                        <Field>
                            <FieldLabel>Argument</FieldLabel>
                            <Input
                                class="font-mono"
                                value={String(params.arg ?? '')}
                                onchange={(e: Event) =>
                                    setBinding(event, { ...params, arg: (e.currentTarget as HTMLInputElement).value })}
                            />
                        </Field>
                        <Button data-variant="ghost" data-size="sm" onclick={() => setBinding(event, null)}>
                            Remove action
                        </Button>
                    {/if}
                {/if}
            </fieldset>
        {/each}
    </div>
{/if}
