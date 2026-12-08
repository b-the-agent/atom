<script lang="ts">
    import { inertia, page, router, useForm } from '@inertiajs/svelte';
    import ChevronsUpDownIcon from '@lucide/svelte/icons/chevrons-up-down';
    import XIcon from '@lucide/svelte/icons/x';
    import { Button } from '@ui-sdk/svelte/button';
    import {
        Dialog,
        DialogBackdrop,
        DialogClose,
        DialogContent,
        DialogDescription,
        DialogTitle,
    } from '@ui-sdk/svelte/dialog';
    import { Field, FieldError, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import {
        Menu,
        MenuContent,
        MenuGroup,
        MenuGroupLabel,
        MenuItem,
        MenuItemIndicator,
        MenuRadioGroup,
        MenuRadioItem,
        MenuSeparator,
        MenuTrigger,
    } from '@ui-sdk/svelte/menu';
    import type { Auth } from '@/types/deviceos';

    const auth = $derived(page.props.auth as Auth);
    const memberships = $derived(auth.memberships ?? []);

    let newTeamOpen = $state(false);
    const newTeam = useForm({ name: '' });

    function switchTeam(value: string) {
        const teamId = Number(value);
        if (teamId !== auth.team?.id) {
            router.put('/current-team', { team_id: teamId });
        }
    }

    function createTeam(event: SubmitEvent) {
        event.preventDefault();
        newTeam.post('/teams', {
            errorBag: 'createTeam',
            onSuccess: () => {
                newTeamOpen = false;
                newTeam.resetAndClearErrors();
            },
        });
    }
</script>

<Menu>
    <MenuTrigger aria-label={`Account and team, current team ${auth.team?.name ?? ''}`} class="h-8 max-w-48 min-w-0 shrink gap-2">
        <span class="truncate">{auth.team?.name ?? auth.user?.name}</span>
        <ChevronsUpDownIcon class="shrink-0 text-fg-subtle" aria-hidden="true" />
    </MenuTrigger>
    <MenuContent align="end" class="w-64">
        <MenuRadioGroup name="team" value={String(auth.team?.id ?? '')} onValueChange={switchTeam}>
            <MenuGroupLabel>Teams</MenuGroupLabel>
            {#each memberships as membership (membership.id)}
                <MenuRadioItem value={String(membership.team_id)} label={membership.team?.name} closeOnSelect>
                    <MenuItemIndicator />
                    <span class="min-w-0 flex-1 truncate">{membership.team?.name}</span>
                    <span class="text-xs text-fg-subtle capitalize">{membership.role}</span>
                </MenuRadioItem>
            {/each}
        </MenuRadioGroup>
        <MenuItem onSelect={() => (newTeamOpen = true)}>New team…</MenuItem>
        <MenuItem>
            {#snippet render({ props })}
                <a {...props} href="/settings" use:inertia>Team settings</a>
            {/snippet}
        </MenuItem>
        <MenuSeparator />
        <MenuGroup>
            <!-- The account is the group's label so menu navigation reads it out with Sign out. -->
            <MenuGroupLabel class="normal-case">
                <span class="block truncate text-sm font-medium text-fg">{auth.user?.name}</span>
                <span class="block truncate text-xs font-normal text-fg-muted">{auth.user?.email}</span>
            </MenuGroupLabel>
            <MenuItem onSelect={() => router.post('/logout')}>Sign out</MenuItem>
        </MenuGroup>
    </MenuContent>
</Menu>

<Dialog
    bind:open={newTeamOpen}
    onOpenChange={(open) => {
        if (!open) {
            newTeam.resetAndClearErrors();
        }
    }}
>
    <DialogBackdrop />
    <DialogContent class="w-[min(26rem,calc(100vw-2rem))]">
        <div class="flex items-start justify-between gap-4">
            <div>
                <DialogTitle>New team</DialogTitle>
                <DialogDescription>
                    A team has its own devices, firmware and API tokens. You become its owner.
                </DialogDescription>
            </div>
            <DialogClose aria-label="Close" data-variant="ghost" data-size="sm">
                <XIcon aria-hidden="true" />
            </DialogClose>
        </div>
        <form onsubmit={createTeam} class="flex flex-col gap-4">
            <Field name="name" invalid={newTeam.errors.name ? true : undefined}>
                <FieldLabel>Team name</FieldLabel>
                <Input
                    bind:value={newTeam.name}
                    required
                    maxlength={80}
                    autocomplete="off"
                    onValueChange={() => newTeam.clearErrors('name')}
                />
                {#if newTeam.errors.name}
                    <FieldError match>{newTeam.errors.name}</FieldError>
                {/if}
            </Field>
            <div class="flex justify-end gap-2">
                <DialogClose>Cancel</DialogClose>
                <Button type="submit" data-variant="solid" disabled={newTeam.processing} focusableWhenDisabled>
                    {newTeam.processing ? 'Creating…' : 'Create team'}
                </Button>
            </div>
        </form>
    </DialogContent>
</Dialog>
