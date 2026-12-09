<script lang="ts">
    import { page, router, useForm } from '@inertiajs/svelte';
    import { createConfirm } from '@ui-sdk/svelte/alert-dialog';
    import { Button } from '@ui-sdk/svelte/button';
    import { Field, FieldDescription, FieldError, FieldLabel } from '@ui-sdk/svelte/field';
    import { Input } from '@ui-sdk/svelte/input';
    import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@ui-sdk/svelte/select';
    import { toast } from '@ui-sdk/svelte/toast';
    import ConfirmDialog, { type ConfirmRequest } from '@/components/ConfirmDialog.svelte';
    import CopyButton from '@/components/CopyButton.svelte';
    import PageHeader from '@/components/PageHeader.svelte';
    import WebhooksSection from '@/components/WebhooksSection.svelte';
    import AppShell from '@/layouts/AppShell.svelte';
    import { createToken, deleteToken } from '@/lib/api';
    import { formatRelativeTime } from '@/lib/format';
    import type {
        ApiToken,
        Auth,
        CreateTokenResponse,
        Membership,
        SettingsProps,
        TeamRole,
        TokenScope,
    } from '@/types/atom';

    let { members, canManage, invitations = [], tokens = [], fleets = [], webhooks = [] }: SettingsProps = $props();


    const auth = $derived(page.props.auth as Auth);
    // The link is flashed once; holding it here keeps it on screen through later partial reloads.
    let invitationLink = $state<string | null>(null);
    $effect(() => {
        const link = (page.flash as Record<string, unknown> | undefined)?.invitationLink;
        if (typeof link === 'string') {
            invitationLink = link;
        }
    });

    const roleLabel: Record<TeamRole, string> = { owner: 'Owner', admin: 'Admin', member: 'Member' };
    const roleHelp: Record<'admin' | 'member', string> = {
        member: 'Members register devices, upload firmware and run rollouts.',
        admin: 'Admins do everything members do, and manage people and API tokens.',
    };
    const assignableRoles = [
        { value: 'member', label: 'Member' },
        { value: 'admin', label: 'Admin' },
    ];

    const scopeLabel: Record<TokenScope, string> = {
        admin: 'Admin',
        fleet: 'Fleet',
        device: 'Device',
        provision: 'Provisioning',
    };
    const scopeHelp: Record<TokenScope, string> = {
        admin: 'Everything in this team, including creating and revoking tokens.',
        fleet: 'Devices, firmware and rollouts. Cannot manage tokens or people. Bind it to one fleet to keep it there, like a Particle product token.',
        device: 'One device’s socket and events.',
        provision:
            'Built into firmware so new devices register themselves in one fleet. They wait in quarantine until approved, unless the fleet approves them automatically.',
    };
    const creatableScopes = [
        { value: 'admin', label: 'Admin' },
        { value: 'fleet', label: 'Fleet' },
        { value: 'provision', label: 'Provisioning' },
    ];

    const confirm = createConfirm<ConfirmRequest>();

    const teamForm = useForm({ name: '' });
    const inviteForm = useForm<{ role: TeamRole }>({ role: 'member' });

    let tokenName = $state('');
    let tokenScope = $state<TokenScope>('admin');
    let tokenFleet = $state('');
    let creatingToken = $state(false);
    let tokenError = $state<string | null>(null);
    let createdToken = $state<CreateTokenResponse | null>(null);

    // A provisioning key always belongs to one fleet; a fleet token may reach them all.
    const fleetChoices = $derived([
        ...(tokenScope === 'fleet' ? [{ value: '', label: 'All fleets' }] : []),
        ...fleets.map((f) => ({ value: String(f.id), label: f.name })),
    ]);
    $effect(() => {
        if (!fleetChoices.some((c) => c.value === tokenFleet)) {
            tokenFleet = fleetChoices[0]?.value ?? '';
        }
    });

    // Tracks the name itself: every Inertia response replaces `auth`, which must not undo unsaved typing.
    const savedTeamName = $derived(auth.team?.name ?? '');
    $effect(() => {
        teamForm.name = savedTeamName;
    });

    function renameTeam(event: SubmitEvent) {
        event.preventDefault();
        teamForm.patch('/settings/team', { preserveScroll: true });
    }

    function invite(event: SubmitEvent) {
        event.preventDefault();
        inviteForm.post('/settings/invitations', { preserveScroll: true });
    }

    function revokeInvitation(id: number) {
        invitationLink = null;
        router.delete(`/settings/invitations/${id}`, { preserveScroll: true });
    }

    async function changeRole(member: Membership, role: string) {
        if (role === member.role) {
            return;
        }
        // The server revokes what an admin handed out when they become a member.
        if (role === 'member') {
            const agreed = await confirm({
                title: `Make ${member.user?.name ?? 'this admin'} a member?`,
                description: 'The API tokens and invite links they created for this team stop working.',
                action: 'Change role',
            });
            if (!agreed) {
                return;
            }
        }
        router.patch(`/settings/members/${member.id}`, { role }, { preserveScroll: true });
    }

    async function removeMember(member: Membership, isSelf: boolean) {
        const team = auth.team?.name ?? 'this team';
        const agreed = await confirm(
            isSelf
                ? {
                      title: `Leave ${team}?`,
                      description:
                          'You lose access to its devices, firmware and events until someone invites you again. API tokens and invite links you created for it stop working.',
                      action: 'Leave team',
                      destructive: true,
                  }
                : {
                      title: `Remove ${member.user?.name ?? 'this member'}?`,
                      description: `They lose access to ${team} right away, and the API tokens and invite links they created for it stop working. Their own team is not affected.`,
                      action: 'Remove member',
                      destructive: true,
                  },
        );
        if (agreed) {
            router.delete(`/settings/members/${member.id}`, { preserveScroll: true });
        }
    }

    async function handleCreateToken(event: SubmitEvent) {
        event.preventDefault();
        if (tokenName.trim() === '') {
            tokenError = 'Name the token so you can recognize it later.';
            return;
        }
        creatingToken = true;
        tokenError = null;
        try {
            createdToken = await createToken({
                name: tokenName.trim(),
                scope: tokenScope,
                fleet_id: tokenScope !== 'admin' && tokenFleet ? Number(tokenFleet) : undefined,
            });
            tokenName = '';
            router.reload({ only: ['tokens'] });
        } catch (err) {
            tokenError = err instanceof Error ? err.message : 'The token was not created.';
        } finally {
            creatingToken = false;
        }
    }

    async function revokeToken(token: ApiToken) {
        const agreed = await confirm({
            title: `Revoke ${token.name}?`,
            description: 'Anything signed in with this token stops working right away. This cannot be undone.',
            action: 'Revoke token',
            destructive: true,
        });
        if (!agreed) {
            return;
        }
        tokenError = null;
        try {
            await deleteToken(token.id);
            if (createdToken?.token.id === token.id) {
                createdToken = null;
            }
            router.reload({ only: ['tokens'] });
            toast.success(`Revoked ${token.name}`);
        } catch (err) {
            toast.error('Token was not revoked', {
                description: err instanceof Error ? err.message : undefined,
            });
        }
    }
</script>

<svelte:head>
    <title>Team settings · Atom</title>
</svelte:head>

<AppShell active="settings" crumbs={[{ label: 'Team settings' }]}>
    <div class="max-w-3xl">
        <PageHeader title="Team settings">
            {#snippet meta()}
                {auth.team?.name} · you are {auth.role === 'member' ? 'a' : 'an'}
                {auth.role}
            {/snippet}
        </PageHeader>

        {#if canManage}
            <section aria-labelledby="team-name-heading" class="border-t border-line py-6">
                <h2 id="team-name-heading" class="text-base font-medium">Team name</h2>
                <form onsubmit={renameTeam} class="mt-4 flex flex-wrap items-start gap-3">
                    <Field name="name" invalid={teamForm.errors.name ? true : undefined} class="min-w-56 flex-1">
                        <FieldLabel class="sr-only">Team name</FieldLabel>
                        <Input
                            bind:value={teamForm.name}
                            required
                            maxlength={80}
                            autocomplete="off"
                            onValueChange={() => teamForm.clearErrors('name')}
                        />
                        <FieldError match="valueMissing">Enter a team name.</FieldError>
                        {#if teamForm.errors.name}
                            <FieldError match>{teamForm.errors.name}</FieldError>
                        {/if}
                    </Field>
                    <Button
                        type="submit"
                        disabled={teamForm.processing || teamForm.name === savedTeamName}
                        focusableWhenDisabled
                    >
                        {teamForm.processing ? 'Saving…' : 'Save'}
                    </Button>
                </form>
            </section>
        {/if}

        <section aria-labelledby="members-heading" class="border-t border-line py-6">
            <h2 id="members-heading" class="text-base font-medium">Members</h2>
            <div class="scroll-thin mt-4 overflow-x-auto">
                <table class="data-table">
                    <thead>
                        <tr>
                            <th scope="col">Name</th>
                            <th scope="col">Email</th>
                            <th scope="col">Role</th>
                            <th scope="col"><span class="sr-only">Actions</span></th>
                        </tr>
                    </thead>
                    <tbody>
                        {#each members as member (member.id)}
                            {@const isSelf = member.user_id === auth.user?.id}
                            <tr>
                                <td class="font-medium text-fg">
                                    {member.user?.name}
                                    {#if isSelf}<span class="font-normal text-fg-muted">(you)</span>{/if}
                                </td>
                                <td class="text-fg-muted">{member.user?.email}</td>
                                <td>
                                    {#if canManage && member.role !== 'owner' && !isSelf}
                                        <Select
                                            items={assignableRoles}
                                            value={member.role}
                                            onValueChange={(value, details) => {
                                                // The select shows the saved role; it changes when the server confirms.
                                                details.cancel();
                                                void changeRole(member, String(value));
                                            }}
                                        >
                                            <SelectTrigger
                                                aria-label={`Role for ${member.user?.name}`}
                                                class="h-8 w-28 min-w-0 justify-between"
                                            >
                                                <SelectValue />
                                            </SelectTrigger>
                                            <SelectContent>
                                                {#each assignableRoles as item (item.value)}
                                                    <SelectItem value={item.value}>{item.label}</SelectItem>
                                                {/each}
                                            </SelectContent>
                                        </Select>
                                    {:else}
                                        {roleLabel[member.role]}
                                    {/if}
                                </td>
                                <td class="text-end">
                                    {#if member.role !== 'owner' && (canManage || isSelf)}
                                        <Button data-size="sm" onclick={() => void removeMember(member, isSelf)}>
                                            {isSelf ? 'Leave team' : 'Remove'}
                                        </Button>
                                    {/if}
                                </td>
                            </tr>
                        {/each}
                    </tbody>
                </table>
            </div>
        </section>

        {#if canManage}
            <section aria-labelledby="invitations-heading" class="border-t border-line py-6">
                <h2 id="invitations-heading" class="text-base font-medium">Invitations</h2>
                <p class="mt-1 text-fg-muted">
                    Each link lets one person join and expires after 7 days. Atom does not email it, so send it
                    yourself.
                </p>

                <form onsubmit={invite} class="mt-4 flex flex-wrap items-start gap-3">
                    <Field class="w-40">
                        <FieldLabel>Role</FieldLabel>
                        <Select
                            items={assignableRoles}
                            value={inviteForm.role}
                            onValueChange={(value) => (inviteForm.role = String(value) as TeamRole)}
                        >
                            <SelectTrigger class="justify-between">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                {#each assignableRoles as item (item.value)}
                                    <SelectItem value={item.value}>{item.label}</SelectItem>
                                {/each}
                            </SelectContent>
                        </Select>
                    </Field>
                    <Button
                        type="submit"
                        data-variant="solid"
                        class="mt-[1.625rem]"
                        disabled={inviteForm.processing}
                        focusableWhenDisabled
                    >
                        {inviteForm.processing ? 'Creating…' : 'Create invite link'}
                    </Button>
                </form>
                <p class="mt-2 text-xs text-fg-muted">
                    {roleHelp[inviteForm.role === 'admin' ? 'admin' : 'member']}
                </p>

                {#if invitationLink}
                    <div class="mt-4" role="status">
                        <p class="mb-1.5 text-xs font-medium text-fg-muted">
                            Copy this invite link now. It is shown once.
                        </p>
                        <div class="flex items-center gap-2 rounded-md border border-warn/50 bg-chrome py-1.5 ps-3 pe-1.5">
                            <code class="min-w-0 flex-1 text-xs break-all text-fg">{invitationLink}</code>
                            <CopyButton text={invitationLink} label="Copy link" showLabel />
                        </div>
                    </div>
                {/if}

                {#if invitations.length > 0}
                    <div class="scroll-thin mt-5 overflow-x-auto">
                        <table class="data-table">
                            <thead>
                                <tr>
                                    <th scope="col">Role</th>
                                    <th scope="col">Created</th>
                                    <th scope="col">Expires</th>
                                    <th scope="col"><span class="sr-only">Actions</span></th>
                                </tr>
                            </thead>
                            <tbody>
                                {#each invitations as invitation (invitation.id)}
                                    <tr>
                                        <td class="text-fg">{roleLabel[invitation.role]}</td>
                                        <td class="text-fg-muted">{formatRelativeTime(invitation.created_at)}</td>
                                        <td class="text-fg-muted">
                                            {new Date(invitation.expires_at).toLocaleDateString(undefined, {
                                                dateStyle: 'medium',
                                            })}
                                        </td>
                                        <td class="text-end">
                                            <Button data-size="sm" onclick={() => revokeInvitation(invitation.id)}>
                                                Revoke
                                            </Button>
                                        </td>
                                    </tr>
                                {/each}
                            </tbody>
                        </table>
                    </div>
                {/if}
            </section>

            <section aria-labelledby="tokens-heading" class="border-t border-line py-6">
                <h2 id="tokens-heading" class="text-base font-medium">API tokens</h2>
                <p class="mt-1 text-fg-muted">
                    For the <code class="text-xs text-fg">atom</code> CLI and the SDK. Device tokens are issued when
                    you register a device.
                </p>

                <form onsubmit={handleCreateToken} class="mt-4 flex flex-wrap items-start gap-3">
                    <Field name="name" class="min-w-48 flex-1">
                        <FieldLabel>Name</FieldLabel>
                        <Input
                            bind:value={tokenName}
                            required
                            maxlength={120}
                            placeholder="laptop CLI"
                            autocomplete="off"
                        />
                        <FieldError match="valueMissing">Name the token so you can recognize it later.</FieldError>
                    </Field>
                    <Field class="w-40">
                        <FieldLabel>Access</FieldLabel>
                        <Select
                            items={creatableScopes}
                            value={tokenScope}
                            onValueChange={(value) => (tokenScope = String(value) as TokenScope)}
                        >
                            <SelectTrigger class="justify-between">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                {#each creatableScopes as item (item.value)}
                                    <SelectItem value={item.value}>{item.label}</SelectItem>
                                {/each}
                            </SelectContent>
                        </Select>
                    </Field>
                    {#if tokenScope === 'fleet' || tokenScope === 'provision'}
                        <Field class="w-48">
                            <FieldLabel>Fleet</FieldLabel>
                            <Select
                                items={fleetChoices}
                                value={tokenFleet}
                                onValueChange={(value) => (tokenFleet = String(value ?? ''))}
                            >
                                <SelectTrigger class="justify-between">
                                    <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                    {#each fleetChoices as item (item.value)}
                                        <SelectItem value={item.value}>{item.label}</SelectItem>
                                    {/each}
                                </SelectContent>
                            </Select>
                        </Field>
                    {/if}
                    <Button
                        type="submit"
                        data-variant="solid"
                        class="mt-[1.625rem]"
                        disabled={creatingToken}
                        focusableWhenDisabled
                    >
                        {creatingToken ? 'Creating…' : 'Create token'}
                    </Button>
                </form>
                <p class="mt-2 text-xs text-fg-muted">{scopeHelp[tokenScope]}</p>

                {#if tokenError}
                    <p role="alert" class="mt-3 text-xs text-danger">{tokenError}</p>
                {/if}

                {#if createdToken}
                    <div class="mt-4" role="status">
                        <p class="mb-1.5 text-xs font-medium text-fg-muted">
                            Copy the token for {createdToken.token.name} now. It is shown once.
                        </p>
                        <div class="flex items-center gap-2 rounded-md border border-warn/50 bg-chrome py-1.5 ps-3 pe-1.5">
                            <code class="min-w-0 flex-1 text-xs break-all text-fg">{createdToken.plaintext}</code>
                            <CopyButton text={createdToken.plaintext} label="Copy token" showLabel />
                        </div>
                    </div>
                {/if}

                {#if tokens.length === 0}
                    <p class="mt-5 border-t border-line pt-5 text-fg-muted">
                        No tokens yet. Create one, then sign the CLI in with
                        <code class="text-xs text-fg">atom login --token</code>.
                    </p>
                {:else}
                    <div class="scroll-thin mt-5 overflow-x-auto">
                        <table class="data-table">
                            <thead>
                                <tr>
                                    <th scope="col">Name</th>
                                    <th scope="col">Access</th>
                                    <th scope="col">Last used</th>
                                    <th scope="col">Created</th>
                                    <th scope="col"><span class="sr-only">Actions</span></th>
                                </tr>
                            </thead>
                            <tbody>
                                {#each tokens as token (token.id)}
                                    <tr>
                                        <td class="font-medium text-fg">{token.name}</td>
                                        <td class="text-fg-muted">
                                            {scopeLabel[token.scope]}{#if token.device}
                                                <span>{' · '}{token.device.name}</span>
                                            {:else if token.fleet}
                                                <span>{' · '}{token.fleet.name}</span>
                                            {:else if token.scope === 'fleet'}
                                                <span>{' · all fleets'}</span>
                                            {/if}
                                            {#if token.permissions?.length}
                                                <span class="mt-0.5 block font-mono text-xs">
                                                    {token.permissions.join(' ')}
                                                </span>
                                            {/if}
                                        </td>
                                        <td class="text-fg-muted">
                                            {token.last_used_at ? formatRelativeTime(token.last_used_at) : 'Never'}
                                        </td>
                                        <td class="text-fg-muted">{formatRelativeTime(token.created_at)}</td>
                                        <td class="text-end">
                                            <Button data-size="sm" onclick={() => void revokeToken(token)}>Revoke</Button>
                                        </td>
                                    </tr>
                                {/each}
                            </tbody>
                        </table>
                    </div>
                {/if}
            </section>

            <WebhooksSection {webhooks} />
        {/if}
    </div>
</AppShell>

<ConfirmDialog {confirm} />
