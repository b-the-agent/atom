<script lang="ts">
    import type { ComponentRenderer } from '@json-render/svelte';
    import type { ComponentProps } from 'svelte';

    let { inner: Inner, ...props }: ComponentProps<ComponentRenderer> & { inner: ComponentRenderer } = $props();
</script>

<!-- A hook for the page's own CSS; display: contents keeps it out of the layout. -->
<div class="contents" data-element={props.element.props.__key} data-type={props.element.type}>
    <Inner {...props} />
</div>
