<script lang="ts" module>
    export type Section = 'devices' | 'events' | 'firmware';

    export type Crumb = { label: string; href?: string };
</script>

<script lang="ts">
    import { inertia, page, router } from '@inertiajs/svelte';
    import ActivityIcon from '@lucide/svelte/icons/activity';
    import BookOpenTextIcon from '@lucide/svelte/icons/book-open-text';
    import BoxesIcon from '@lucide/svelte/icons/boxes';
    import ChevronRightIcon from '@lucide/svelte/icons/chevron-right';
    import CpuIcon from '@lucide/svelte/icons/cpu';
    import LayoutDashboardIcon from '@lucide/svelte/icons/layout-dashboard';
    import PackageIcon from '@lucide/svelte/icons/package';
    import PlugIcon from '@lucide/svelte/icons/plug';
    import RocketIcon from '@lucide/svelte/icons/rocket';
    import SettingsIcon from '@lucide/svelte/icons/settings';
    import { toast, Toast, ToastClose, ToastDescription, ToastRegion, ToastTitle } from '@ui-sdk/svelte/toast';
    import { untrack, type Component, type Snippet } from 'svelte';
    import AccountMenu from '@/components/AccountMenu.svelte';
    import Logo from '@/components/Logo.svelte';
    import Status, { connectionLabel, connectionTone } from '@/components/Status.svelte';
    import Tip from '@/components/Tip.svelte';
    import type { Auth, ConnectionState } from '@/types/atom';

    interface Props {
        active: NavId | 'settings';
        crumbs: Crumb[];
        /** Pages without a live socket leave this out and the indicator is hidden. */
        connectionState?: ConnectionState;
        /** Section links stay on the current page when it renders the sections itself. */
        samePage?: boolean;
        scope?: Snippet;
        children: Snippet;
    }

    let { active, crumbs, connectionState, samePage = false, scope, children }: Props = $props();

    // Dashboards, fleets, ledgers, rollouts and connectors are their own pages; the other sections are parts of the devices page.
    type NavId = Section | 'dashboards' | 'fleets' | 'ledgers' | 'rollouts' | 'connectors';

    const sections: { id: NavId; label: string; icon: Component; page?: string }[] = [
        { id: 'devices', label: 'Devices', icon: CpuIcon },
        { id: 'dashboards', label: 'Dashboards', icon: LayoutDashboardIcon, page: '/dashboards' },
        { id: 'fleets', label: 'Fleets', icon: BoxesIcon, page: '/fleets' },
        { id: 'events', label: 'Events', icon: ActivityIcon },
        { id: 'firmware', label: 'Firmware', icon: PackageIcon },
        { id: 'ledgers', label: 'Ledgers', icon: BookOpenTextIcon, page: '/ledgers' },
        { id: 'rollouts', label: 'Rollouts', icon: RocketIcon, page: '/rollouts' },
        { id: 'connectors', label: 'Connectors', icon: PlugIcon, page: '/connectors' },
    ];

    const signedIn = $derived(Boolean((page.props.auth as Auth | undefined)?.user));

    // The server flashes a one-line status after redirects such as joining or creating a team.
    $effect(() => {
        const status = (page.flash as Record<string, unknown> | undefined)?.status;
        if (typeof status === 'string' && status !== '') {
            // One id, so a page load that delivers the same flash twice updates the toast instead of stacking it.
            untrack(() => toast.success(status, { id: 'flash-status' }));
        }
    });

    function sectionHref(id: NavId): string {
        const page = sections.find((s) => s.id === id)?.page;
        if (page) {
            return page;
        }
        return samePage ? `#${id}` : `/#${id}`;
    }

    function visitSection(event: MouseEvent, id: NavId) {
        const isPage = Boolean(sections.find((s) => s.id === id)?.page);
        if ((samePage && !isPage) || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey) {
            return;
        }
        event.preventDefault();
        router.visit(sectionHref(id));
    }
</script>

<div class="min-h-dvh md:ps-14">
    <aside class="fixed inset-y-0 start-0 z-30 hidden w-14 flex-col border-e border-line bg-chrome md:flex">
        <a href="/" use:inertia class="flex h-12 items-center justify-center border-b border-line text-fg" aria-label="Atom home">
            <Logo />
        </a>
        <nav aria-label="Sections" class="flex flex-col items-center gap-1 py-3">
            {#each sections as item (item.id)}
                <Tip label={item.label} side="right">
                    {#snippet trigger(props)}
                        <a
                            {...props}
                            href={sectionHref(item.id)}
                            onclick={(event: MouseEvent) => visitSection(event, item.id)}
                            aria-current={active === item.id ? 'page' : undefined}
                            class={[
                                'flex size-9 items-center justify-center rounded-md transition-colors duration-150',
                                active === item.id
                                    ? 'bg-hover text-fg'
                                    : 'text-fg-subtle hover:bg-raised hover:text-fg',
                            ]}
                        >
                            <item.icon size={18} strokeWidth={1.75} aria-hidden="true" />
                        </a>
                    {/snippet}
                </Tip>
            {/each}
        </nav>
        {#if signedIn}
            <div class="mt-auto flex flex-col items-center border-t border-line py-3">
                <Tip label="Team settings" side="right">
                    {#snippet trigger(props)}
                        <a
                            {...props}
                            href="/settings"
                            use:inertia
                            aria-current={active === 'settings' ? 'page' : undefined}
                            class={[
                                'flex size-9 items-center justify-center rounded-md transition-colors duration-150',
                                active === 'settings'
                                    ? 'bg-hover text-fg'
                                    : 'text-fg-subtle hover:bg-raised hover:text-fg',
                            ]}
                        >
                            <SettingsIcon size={18} strokeWidth={1.75} aria-hidden="true" />
                        </a>
                    {/snippet}
                </Tip>
            </div>
        {/if}
    </aside>

    <header class="sticky top-0 z-20 border-b border-line bg-chrome">
        <div class="flex h-12 items-center gap-3 px-4 md:px-6">
            <a href="/" use:inertia class="text-fg md:hidden" aria-label="Atom home">
                <Logo />
            </a>

            {#if scope}
                {@render scope()}
            {/if}

            <nav aria-label="Breadcrumb" class={['min-w-0 flex-1', crumbs.length < 2 && 'max-md:invisible']}>
                <ol class="flex items-center gap-1.5 text-sm">
                    {#each crumbs as crumb, index (index)}
                        {#if index > 0}
                            <li aria-hidden="true" class="text-fg-subtle">
                                <ChevronRightIcon size={14} />
                            </li>
                        {/if}
                        <li class="min-w-0 truncate">
                            {#if crumb.href && index < crumbs.length - 1}
                                <a href={crumb.href} use:inertia class="text-fg-muted transition-colors hover:text-fg">
                                    {crumb.label}
                                </a>
                            {:else}
                                <span aria-current="page" class="text-fg">{crumb.label}</span>
                            {/if}
                        </li>
                    {/each}
                </ol>
            </nav>

            {#if connectionState}
                <Status tone={connectionTone(connectionState)} pulse class="text-xs text-fg-muted">
                    <span class="max-sm:sr-only">{connectionLabel[connectionState]}</span>
                </Status>
            {/if}
            {#if signedIn}
                <AccountMenu />
            {/if}
        </div>

        <nav aria-label="Sections" class="scroll-thin relative flex gap-5 overflow-x-auto border-t border-line px-4 whitespace-nowrap md:hidden">
            {#each sections as item (item.id)}
                <a
                    href={sectionHref(item.id)}
                    onclick={(event) => visitSection(event, item.id)}
                    aria-current={active === item.id ? 'page' : undefined}
                    class={[
                        '-mb-px flex h-10 items-center gap-2 border-b text-sm font-medium',
                        active === item.id ? 'border-fg text-fg' : 'border-transparent text-fg-muted',
                    ]}
                >
                    <item.icon size={16} strokeWidth={1.75} aria-hidden="true" class="max-[420px]:hidden" />
                    {item.label}
                </a>
            {/each}
            {#if signedIn}
                <a
                    href="/settings"
                    use:inertia
                    aria-current={active === 'settings' ? 'page' : undefined}
                    class={[
                        '-mb-px ms-auto flex h-10 items-center gap-2 border-b text-sm font-medium',
                        active === 'settings' ? 'border-fg text-fg' : 'border-transparent text-fg-muted',
                    ]}
                >
                    <SettingsIcon size={16} strokeWidth={1.75} aria-hidden="true" />
                    <span class="max-[420px]:sr-only">Settings</span>
                </a>
            {/if}
        </nav>
    </header>

    <main class="px-4 py-6 md:px-6">
        {@render children()}
    </main>
</div>

<ToastRegion side="bottom" align="end">
    <Toast>
        <ToastTitle />
        <ToastDescription />
        <ToastClose aria-label="Dismiss" />
    </Toast>
</ToastRegion>
