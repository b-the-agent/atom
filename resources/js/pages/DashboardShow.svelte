<script lang="ts">
    import { router } from '@inertiajs/svelte';
    import ExternalLinkIcon from '@lucide/svelte/icons/external-link';
    import PencilIcon from '@lucide/svelte/icons/pencil';
    import Redo2Icon from '@lucide/svelte/icons/redo-2';
    import Trash2Icon from '@lucide/svelte/icons/trash-2';
    import Undo2Icon from '@lucide/svelte/icons/undo-2';
    import XIcon from '@lucide/svelte/icons/x';
    import { createConfirm } from '@ui-sdk/svelte/alert-dialog';
    import { Button } from '@ui-sdk/svelte/button';
    import {
        Dialog,
        DialogBackdrop,
        DialogClose,
        DialogContent,
        DialogDescription,
        DialogTitle,
    } from '@ui-sdk/svelte/dialog';
    import { Field, FieldDescription, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { Switch, SwitchThumb } from '@ui-sdk/svelte/switch';
    import { toast } from '@ui-sdk/svelte/toast';
    import { onDestroy } from 'svelte';
    import ConfirmDialog, { type ConfirmRequest } from '@/components/ConfirmDialog.svelte';
    import PageHeader from '@/components/PageHeader.svelte';
    import DashboardView from '@/dashboards/DashboardView.svelte';
    import Editor from '@/dashboards/editor/Editor.svelte';
    import { EditorState } from '@/dashboards/editor/editor.svelte';
    import { dashboardKernel } from '@/dashboards/kernel';
    import { TeamSource } from '@/dashboards/sources.svelte';
    import { emptySpec, isSpec } from '@/dashboards/spec.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import { ApiError, deleteDashboard, updateDashboard } from '@/lib/api';
    import type { Dashboard, DashboardShowProps } from '@/types/atom';

    let { dashboard: initial, devices, canManage }: DashboardShowProps = $props();

    const kernel = dashboardKernel();
    // svelte-ignore state_referenced_locally
    let dashboard = $state<Dashboard>(initial);
    // svelte-ignore state_referenced_locally
    const source = new TeamSource(devices, isSpec(initial.spec) ? initial.spec.state : undefined);
    // svelte-ignore state_referenced_locally
    const editor = new EditorState(kernel, isSpec(initial.spec) ? initial.spec : emptySpec());
    onDestroy(() => source.close());

    let editing = $state(typeof window !== 'undefined' && new URLSearchParams(window.location.search).has('edit'));
    let saving = $state(false);
    // svelte-ignore state_referenced_locally
    let name = $state(initial.name);
    let publishOpen = $state(false);
    let slug = $state('');
    let isPublic = $state(false);
    let interactive = $state(false);
    let publishError = $state<string | null>(null);

    const confirm = createConfirm<ConfirmRequest>();

    async function save(): Promise<boolean> {
        saving = true;
        try {
            dashboard = await updateDashboard(dashboard.id, {
                name: name.trim() || dashboard.name,
                spec: editor.spec,
                version: dashboard.version,
            });
            editor.markSaved();
            return true;
        } catch (err) {
            if (err instanceof ApiError && err.status === 409) {
                toast.error('Someone else changed this dashboard. Reload to see their version; your edits stay here until then.');
            } else {
                toast.error(err instanceof Error ? err.message : 'The dashboard could not be saved.');
            }
            return false;
        } finally {
            saving = false;
        }
    }

    async function done() {
        if ((editor.dirty || name !== dashboard.name) && !(await save())) {
            return;
        }
        editing = false;
        editor.select(null);
    }

    function openPublish() {
        slug = dashboard.slug ?? dashboard.name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
        isPublic = dashboard.public;
        interactive = dashboard.interactive;
        publishError = null;
        publishOpen = true;
    }

    async function publish(e: SubmitEvent) {
        e.preventDefault();
        try {
            dashboard = await updateDashboard(dashboard.id, {
                slug: slug.trim() || null,
                public: isPublic,
                interactive,
            });
            publishOpen = false;
            toast.success(dashboard.public ? `Published at /d/${dashboard.slug}` : 'Unpublished');
        } catch (err) {
            publishError = err instanceof Error ? err.message : 'Could not publish.';
        }
    }

    async function remove() {
        const agreed = await confirm({
            title: `Delete ${dashboard.name}?`,
            description: 'The dashboard and its public address go away. Devices are not affected.',
            action: 'Delete dashboard',
            destructive: true,
        });
        if (agreed) {
            await deleteDashboard(dashboard.id);
            router.visit('/dashboards');
        }
    }
</script>

<svelte:head>
    <title>{dashboard.name} · Atom</title>
</svelte:head>

<svelte:window
    onbeforeunload={(e) => {
        if (editing && editor.dirty) {
            e.preventDefault();
        }
    }}
/>

<AppShell active="dashboards" crumbs={[{ label: 'Dashboards', href: '/dashboards' }, { label: dashboard.name }]}>
    {#if editing}
        <div class="mb-5 flex flex-wrap items-center justify-between gap-3">
            <Input bind:value={name} aria-label="Dashboard name" class="max-w-xs text-base font-medium" maxlength={100} />
            <div class="flex flex-wrap items-center gap-2">
                <Button data-variant="ghost" aria-label="Undo" disabled={!editor.canUndo} onclick={() => editor.undo()}>
                    <Undo2Icon aria-hidden="true" />
                </Button>
                <Button data-variant="ghost" aria-label="Redo" disabled={!editor.canRedo} onclick={() => editor.redo()}>
                    <Redo2Icon aria-hidden="true" />
                </Button>
                <Button data-variant="ghost" aria-label="Delete dashboard" onclick={remove}>
                    <Trash2Icon aria-hidden="true" />
                </Button>
                <Button data-variant="outline" disabled={saving || !editor.dirty} onclick={save}>
                    {editor.dirty ? 'Save' : 'Saved'}
                </Button>
                <Button data-variant="solid" disabled={saving} onclick={done}>Done</Button>
            </div>
        </div>
        <Editor {editor} {source} />
    {:else}
        <PageHeader title={dashboard.name}>
            {#snippet meta()}
                {#if dashboard.public && dashboard.slug}
                    Published at <a class="font-mono underline-offset-4 hover:underline" href={`/d/${dashboard.slug}`}
                        >/d/{dashboard.slug}</a
                    >{dashboard.interactive ? ', with working controls' : ', view only'}
                {:else}
                    Only your team sees this dashboard.
                {/if}
            {/snippet}
            {#snippet actions()}
                {#if dashboard.public && dashboard.slug}
                    <Button data-variant="ghost" onclick={() => window.open(`/d/${dashboard.slug}`, '_blank')}>
                        <ExternalLinkIcon aria-hidden="true" />
                        Open
                    </Button>
                {/if}
                {#if canManage}
                    <Button data-variant="outline" onclick={openPublish}>Publish</Button>
                {/if}
                <Button data-variant="solid" onclick={() => (editing = true)}>
                    <PencilIcon aria-hidden="true" />
                    Edit
                </Button>
            {/snippet}
        </PageHeader>
        {#if Object.keys(editor.spec.elements).length <= 1}
            <div class="panel flex flex-col items-center px-6 py-20 text-center">
                <p class="text-base font-medium">This dashboard is empty</p>
                <p class="mt-1 max-w-md text-fg-muted">Add widgets for your devices, or ask an agent to build it.</p>
                <Button data-variant="solid" class="mt-5" onclick={() => (editing = true)}>Add widgets</Button>
            </div>
        {:else}
            <DashboardView spec={editor.spec} {kernel} {source} />
        {/if}
    {/if}
</AppShell>

<Dialog bind:open={publishOpen}>
    <DialogBackdrop />
    <DialogContent class="w-[min(28rem,calc(100vw-2rem))]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>Publish dashboard</DialogTitle>
                <DialogDescription>Give it an address anyone with the link can open, without signing in.</DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>
        <form onsubmit={publish} class="flex flex-col gap-4">
            <Field>
                <FieldLabel>Address</FieldLabel>
                <div class="flex items-center gap-1 font-mono text-sm">
                    <span class="text-fg-muted">/d/</span>
                    <Input bind:value={slug} class="font-mono" pattern="[a-z0-9][a-z0-9\-]{'{'}1,62{'}'}" maxlength={63} />
                </div>
                <FieldDescription>Lowercase letters, digits and dashes.</FieldDescription>
            </Field>
            <label class="flex items-center justify-between gap-4 text-sm">
                Public
                <Switch bind:checked={isPublic}><SwitchThumb /></Switch>
            </label>
            <label class="flex items-center justify-between gap-4 text-sm">
                <span>
                    Working controls
                    <span class="block text-xs text-fg-muted">
                        Visitors can use its switches and buttons, but only on the devices and functions it shows.
                    </span>
                </span>
                <Switch bind:checked={interactive} disabled={!isPublic}><SwitchThumb /></Switch>
            </label>
            {#if publishError}
                <p role="alert" class="text-xs text-danger">{publishError}</p>
            {/if}
            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button type="submit" data-variant="solid">Save</Button>
            </div>
        </form>
    </DialogContent>
</Dialog>

<ConfirmDialog {confirm} />
