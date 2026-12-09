<script lang="ts">
    import DoorOpenIcon from '@lucide/svelte/icons/door-open';
    import FanIcon from '@lucide/svelte/icons/fan';
    import LightbulbIcon from '@lucide/svelte/icons/lightbulb';
    import LockIcon from '@lucide/svelte/icons/lock';
    import PlugIcon from '@lucide/svelte/icons/plug';
    import PowerIcon from '@lucide/svelte/icons/power';

    // The lit or unlit face shared by DeviceState and DeviceEvent.
    let {
        on,
        icon = 'power',
        label,
        text,
        detail,
    }: { on: boolean | undefined; icon?: string; label: string; text: string; detail?: string } = $props();

    const icons = { light: LightbulbIcon, power: PowerIcon, plug: PlugIcon, fan: FanIcon, door: DoorOpenIcon, lock: LockIcon };
    const Icon = $derived(icons[icon as keyof typeof icons] ?? PowerIcon);
</script>

<span class="flex min-w-0 items-center gap-3">
    <span
        class={[
            'grid size-11 shrink-0 place-items-center rounded-full border transition-colors',
            on
                ? 'border-transparent bg-(--color-accent) text-(--color-canvas) shadow-[0_0_24px_-4px_var(--color-accent)]'
                : 'border-line bg-transparent text-fg-muted',
        ]}
    >
        <Icon class="size-5" aria-hidden="true" />
    </span>
    <span class="flex min-w-0 flex-col items-start">
        <span class="truncate text-xs text-fg-muted">{label}</span>
        <span class={['truncate text-xl font-medium', on === false && 'text-fg-muted']}>{text}</span>
        {#if detail}<span class="truncate text-xs text-fg-subtle">{detail}</span>{/if}
    </span>
</span>
