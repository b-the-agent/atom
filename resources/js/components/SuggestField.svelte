<script lang="ts">
    import {
        Autocomplete,
        AutocompleteContent,
        AutocompleteInput,
        AutocompleteItem,
        AutocompleteLabel,
        AutocompleteList,
    } from '@ui-sdk/svelte/autocomplete';

    interface Props {
        value: string;
        label: string;
        suggestions: string[];
        placeholder?: string;
        required?: boolean;
    }

    let { value = $bindable(), label, suggestions, placeholder, required = false }: Props = $props();

    const items = $derived(Array.from(new Set(suggestions)));
</script>

<div class="flex min-w-0 flex-col gap-1.5">
    <Autocomplete {value} onValueChange={(next) => (value = next)} openOnFocus filter={false} {required}>
        <AutocompleteLabel>{label}</AutocompleteLabel>
        <AutocompleteInput {placeholder} class="font-mono" />
        <AutocompleteContent>
            <AutocompleteList>
                {#each items as item (item)}
                    <AutocompleteItem value={item} class="font-mono">{item}</AutocompleteItem>
                {/each}
            </AutocompleteList>
        </AutocompleteContent>
    </Autocomplete>
</div>
