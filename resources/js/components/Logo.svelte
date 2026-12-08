<script lang="ts">
    interface Props {
        size?: number;
    }

    let { size = 22 }: Props = $props();
</script>

<svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <ellipse cx="12" cy="12" rx="10" ry="4.2" transform="rotate(-35 12 12)" stroke="currentColor" stroke-width="1.5" />
    <ellipse cx="12" cy="12" rx="10" ry="4.2" transform="rotate(35 12 12)" stroke="currentColor" stroke-width="1.5" />
    <circle cx="12" cy="12" r="2.4" class="fill-signal" />
</svg>
