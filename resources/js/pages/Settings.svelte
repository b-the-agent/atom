<script lang="ts">
    import { Link, page, router, useForm } from '@inertiajs/svelte';
    import AccountMenu from '@/components/AccountMenu.svelte';
    import TextField from '@/components/TextField.svelte';
    import { createToken, deleteToken } from '@/lib/api';
    import { copyToClipboard, formatRelativeTime } from '@/lib/format';
    import type { Auth, CreateTokenResponse, Membership, SettingsProps, TeamRole, TokenScope } from '@/types/deviceos';

    let { members, canManage, invitations = [], tokens = [] }: SettingsProps = $props();

    const auth = $derived(page.props.auth as Auth);
    const flash = $derived(page.flash as Record<string, unknown>);
    const status = $derived(typeof flash.status === 'string' ? flash.status : null);

    const teamForm = useForm({ name: '' });
    const inviteForm = useForm<{ role: TeamRole }>({ role: 'member' });

    let tokenName = $state('');
    let tokenScope = $state<TokenScope>('admin');
    let creatingToken = $state(false);
    let tokenError = $state<string | null>(null);
    let createdToken = $state<CreateTokenResponse | null>(null);
    let invitationLink = $state<string | null>(null);
    let copied = $state<'link' | 'token' | null>(null);
    let confirmingMemberId = $state<number | null>(null);
    let confirmingTokenId = $state<number | null>(null);

    $effect(() => {
        teamForm.name = auth.team?.name ?? '';
    });

    // Flash data is gone after the next visit, and the link cannot be shown again.
    $effect(() => {
        if (typeof flash.invitationLink === 'string') invitationLink = flash.invitationLink;
    });

    function renameTeam(e: SubmitEvent) {
        e.preventDefault();
        teamForm.patch('/settings/team', { preserveScroll: true });
    }

    function invite(e: SubmitEvent) {
        e.preventDefault();
        inviteForm.post('/settings/invitations', { preserveScroll: true });
    }

    function revokeInvitation(id: number) {
        invitationLink = null;
        router.delete(`/settings/invitations/${id}`, { preserveScroll: true });
    }

    function changeRole(member: Membership, role: string) {
        router.patch(`/settings/members/${member.id}`, { role }, { preserveScroll: true });
    }

    function removeMember(member: Membership) {
        confirmingMemberId = null;
        router.delete(`/settings/members/${member.id}`, { preserveScroll: true });
    }

    async function copy(kind: 'link' | 'token', text: string) {
        if (await copyToClipboard(text)) {
            copied = kind;
            setTimeout(() => (copied = null), 2000);
        }
    }

    async function handleCreateToken(e: SubmitEvent) {
        e.preventDefault();
        creatingToken = true;
        tokenError = null;
        try {
            createdToken = await createToken({ name: tokenName.trim(), scope: tokenScope });
            tokenName = '';
            router.reload({ only: ['tokens'] });
        } catch (err) {
            tokenError = err instanceof Error ? err.message : 'Could not create the token.';
        } finally {
            creatingToken = false;
        }
    }

    async function handleRevokeToken(id: number) {
        confirmingTokenId = null;
        tokenError = null;
        try {
            await deleteToken(id);
            router.reload({ only: ['tokens'] });
        } catch (err) {
            tokenError = err instanceof Error ? err.message : 'Could not revoke the token.';
        }
    }

    const scopeHelp: Record<TokenScope, string> = {
        admin: 'Everything, including tokens',
        fleet: 'Devices, firmware, and rollouts',
        device: 'One device’s socket and events',
    };
</script>

<svelte:head>
    <title>Team settings — DIY DeviceOS</title>
</svelte:head>

<div class="min-h-screen bg-zinc-950 text-zinc-100">
    <header class="sticky top-0 z-30 border-b border-zinc-800/90 bg-zinc-950/90 backdrop-blur-md">
        <div class="mx-auto flex max-w-4xl flex-wrap items-center justify-between gap-3 px-4 py-3.5 sm:px-6">
            <div class="flex min-w-0 items-center gap-3">
                <Link
                    href="/"
                    class="inline-flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-1.5 font-mono text-xs text-zinc-300 transition hover:border-zinc-700 hover:text-zinc-100"
                >
                    ← Fleet
                </Link>
                <div class="min-w-0">
                    <h1 class="truncate text-base font-semibold tracking-tight text-zinc-100">Team settings</h1>
                    <p class="truncate font-mono text-[11px] text-zinc-400">{auth.team?.name} · you are {auth.role}</p>
                </div>
            </div>
            <AccountMenu />
        </div>
    </header>

    <main class="mx-auto max-w-4xl space-y-6 px-4 py-6 sm:px-6">
        {#if status}
            <p role="status" class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-sm text-emerald-200">
                {status}
            </p>
        {/if}

        {#if canManage}
            <section class="rounded-xl border border-zinc-800 bg-zinc-900/70" aria-labelledby="team-name-heading">
                <div class="border-b border-zinc-800 px-4 py-3">
                    <h2 id="team-name-heading" class="text-sm font-semibold tracking-tight text-zinc-100">Team name</h2>
                </div>
                <form onsubmit={renameTeam} class="flex flex-wrap items-end gap-3 p-4">
                    <div class="min-w-56 flex-1">
                        <TextField
                            id="team-name"
                            label="Name"
                            type="text"
                            required
                            maxlength={80}
                            bind:value={teamForm.name}
                            error={teamForm.errors.name}
                        />
                    </div>
                    <button
                        type="submit"
                        disabled={teamForm.processing || teamForm.name === auth.team?.name}
                        class="cursor-pointer rounded-lg border border-zinc-700 bg-zinc-900 px-3.5 py-2 text-sm font-medium text-zinc-200 transition hover:border-cyan-500/50 hover:text-cyan-300 disabled:cursor-not-allowed disabled:opacity-50"
                    >
                        Save
                    </button>
                </form>
            </section>
        {/if}

        <section class="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/70" aria-labelledby="members-heading">
            <div class="flex items-center gap-2 border-b border-zinc-800 px-4 py-3">
                <h2 id="members-heading" class="text-sm font-semibold tracking-tight text-zinc-100">Members</h2>
                <span class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">{members.length}</span>
            </div>
            <ul class="divide-y divide-zinc-800">
                {#each members as member (member.id)}
                    {@const isSelf = member.user_id === auth.user?.id}
                    <li class="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                        <div class="min-w-0">
                            <p class="truncate text-sm font-medium text-zinc-100">
                                {member.user?.name}
                                {#if isSelf}<span class="font-normal text-zinc-400">(you)</span>{/if}
                            </p>
                            <p class="truncate font-mono text-[11px] text-zinc-400">{member.user?.email}</p>
                        </div>
                        <div class="flex items-center gap-2">
                            {#if canManage && member.role !== 'owner' && !isSelf}
                                <select
                                    value={member.role}
                                    onchange={(e) => changeRole(member, e.currentTarget.value)}
                                    aria-label={`Role for ${member.user?.name}`}
                                    class="rounded-md border border-zinc-800 bg-zinc-950 px-2 py-1.5 font-mono text-xs text-zinc-200 focus:border-cyan-500/60 focus:outline-none"
                                >
                                    <option value="admin">admin</option>
                                    <option value="member">member</option>
                                </select>
                            {:else}
                                <span class="rounded border border-zinc-800 bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-300">
                                    {member.role}
                                </span>
                            {/if}

                            {#if member.role !== 'owner' && (canManage || isSelf)}
                                {#if confirmingMemberId === member.id}
                                    <button
                                        type="button"
                                        onclick={() => removeMember(member)}
                                        class="cursor-pointer rounded-md border border-rose-500/40 bg-rose-500/15 px-2.5 py-1.5 text-xs font-medium text-rose-200 hover:bg-rose-500/25"
                                    >
                                        Confirm
                                    </button>
                                    <button
                                        type="button"
                                        onclick={() => (confirmingMemberId = null)}
                                        class="cursor-pointer rounded-md border border-zinc-800 px-2.5 py-1.5 text-xs text-zinc-300 hover:border-zinc-700"
                                    >
                                        Cancel
                                    </button>
                                {:else}
                                    <button
                                        type="button"
                                        onclick={() => (confirmingMemberId = member.id)}
                                        class="cursor-pointer rounded-md border border-zinc-800 px-2.5 py-1.5 text-xs text-zinc-300 transition hover:border-rose-500/40 hover:text-rose-200"
                                    >
                                        {isSelf ? 'Leave team' : 'Remove'}
                                    </button>
                                {/if}
                            {/if}
                        </div>
                    </li>
                {/each}
            </ul>
        </section>

        {#if canManage}
            <section class="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/70" aria-labelledby="invitations-heading">
                <div class="border-b border-zinc-800 px-4 py-3">
                    <h2 id="invitations-heading" class="text-sm font-semibold tracking-tight text-zinc-100">Invitations</h2>
                    <p class="mt-0.5 text-xs text-zinc-400">
                        Each link lets one person join and expires after 7 days. Send it to them yourself.
                    </p>
                </div>

                <form onsubmit={invite} class="flex flex-wrap items-end gap-3 p-4">
                    <div>
                        <label for="invite-role" class="block text-xs font-medium text-zinc-300">Role</label>
                        <select
                            id="invite-role"
                            bind:value={inviteForm.role}
                            class="mt-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 text-sm text-zinc-100 focus:border-cyan-500/60 focus:outline-none"
                        >
                            <option value="member">Member: operates devices</option>
                            <option value="admin">Admin: also manages people and tokens</option>
                        </select>
                    </div>
                    <button
                        type="submit"
                        disabled={inviteForm.processing}
                        class="cursor-pointer rounded-lg bg-cyan-400 px-3.5 py-2 text-sm font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:opacity-60"
                    >
                        Create invite link
                    </button>
                </form>

                {#if invitationLink}
                    <div class="mx-4 mb-4 rounded-lg border border-cyan-500/30 bg-cyan-500/5 p-3" role="status">
                        <p class="text-xs text-cyan-200">Copy this link now. It won't be shown again.</p>
                        <div class="mt-2 flex items-center gap-2">
                            <code class="min-w-0 flex-1 truncate rounded-md border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-200">
                                {invitationLink}
                            </code>
                            <button
                                type="button"
                                onclick={() => invitationLink && copy('link', invitationLink)}
                                class="cursor-pointer rounded-md border border-zinc-700 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:border-cyan-500/50 hover:text-cyan-300"
                            >
                                {copied === 'link' ? 'Copied' : 'Copy'}
                            </button>
                        </div>
                    </div>
                {/if}

                {#if invitations.length > 0}
                    <ul class="divide-y divide-zinc-800 border-t border-zinc-800">
                        {#each invitations as invitation (invitation.id)}
                            <li class="flex items-center justify-between gap-3 px-4 py-3">
                                <p class="text-sm text-zinc-200">
                                    <span class="font-mono text-xs text-cyan-300">{invitation.role}</span>
                                    <span class="text-zinc-400">
                                        · created {formatRelativeTime(invitation.created_at)} · expires
                                        {new Date(invitation.expires_at).toLocaleDateString()}
                                    </span>
                                </p>
                                <button
                                    type="button"
                                    onclick={() => revokeInvitation(invitation.id)}
                                    class="cursor-pointer rounded-md border border-zinc-800 px-2.5 py-1.5 text-xs text-zinc-300 transition hover:border-rose-500/40 hover:text-rose-200"
                                >
                                    Revoke
                                </button>
                            </li>
                        {/each}
                    </ul>
                {/if}
            </section>

            <section class="overflow-hidden rounded-xl border border-zinc-800 bg-zinc-900/70" aria-labelledby="tokens-heading">
                <div class="border-b border-zinc-800 px-4 py-3">
                    <h2 id="tokens-heading" class="text-sm font-semibold tracking-tight text-zinc-100">API tokens</h2>
                    <p class="mt-0.5 text-xs text-zinc-400">
                        For the <span class="font-mono">atom</span> CLI and the SDK. Device tokens are issued when you register a device.
                    </p>
                </div>

                <form onsubmit={handleCreateToken} class="flex flex-wrap items-end gap-3 p-4">
                    <div class="min-w-48 flex-1">
                        <TextField
                            id="token-name"
                            label="Name"
                            type="text"
                            required
                            maxlength={120}
                            placeholder="e.g. laptop CLI"
                            bind:value={tokenName}
                        />
                    </div>
                    <div>
                        <label for="token-scope" class="block text-xs font-medium text-zinc-300">Access</label>
                        <select
                            id="token-scope"
                            bind:value={tokenScope}
                            class="mt-1.5 rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 text-sm text-zinc-100 focus:border-cyan-500/60 focus:outline-none"
                        >
                            <option value="admin">Admin: {scopeHelp.admin.toLowerCase()}</option>
                            <option value="fleet">Fleet: {scopeHelp.fleet.toLowerCase()}</option>
                        </select>
                    </div>
                    <button
                        type="submit"
                        disabled={creatingToken || tokenName.trim() === ''}
                        class="cursor-pointer rounded-lg bg-cyan-400 px-3.5 py-2 text-sm font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:cursor-not-allowed disabled:opacity-60"
                    >
                        Create token
                    </button>
                </form>

                {#if tokenError}
                    <p role="alert" class="mx-4 mb-4 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
                        {tokenError}
                    </p>
                {/if}

                {#if createdToken}
                    <div class="mx-4 mb-4 rounded-lg border border-cyan-500/30 bg-cyan-500/5 p-3" role="status">
                        <p class="text-xs text-cyan-200">
                            Copy the token for “{createdToken.token.name}” now. It won't be shown again.
                        </p>
                        <div class="mt-2 flex items-center gap-2">
                            <code class="min-w-0 flex-1 truncate rounded-md border border-zinc-800 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-200">
                                {createdToken.plaintext}
                            </code>
                            <button
                                type="button"
                                onclick={() => createdToken && copy('token', createdToken.plaintext)}
                                class="cursor-pointer rounded-md border border-zinc-700 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:border-cyan-500/50 hover:text-cyan-300"
                            >
                                {copied === 'token' ? 'Copied' : 'Copy'}
                            </button>
                        </div>
                    </div>
                {/if}

                {#if tokens.length === 0}
                    <p class="border-t border-zinc-800 px-4 py-6 text-center text-xs text-zinc-400">
                        No tokens yet. Create one to sign the CLI in with <span class="font-mono">atom login --token</span>.
                    </p>
                {:else}
                    <ul class="divide-y divide-zinc-800 border-t border-zinc-800">
                        {#each tokens as token (token.id)}
                            <li class="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                                <div class="min-w-0">
                                    <p class="truncate text-sm font-medium text-zinc-100">{token.name}</p>
                                    <p class="truncate font-mono text-[11px] text-zinc-400">
                                        {token.scope} · {scopeHelp[token.scope]}
                                        {#if token.device}· {token.device.name}{/if}
                                        · {token.last_used_at ? `used ${formatRelativeTime(token.last_used_at)}` : 'never used'}
                                    </p>
                                </div>
                                {#if confirmingTokenId === token.id}
                                    <div class="flex items-center gap-2">
                                        <button
                                            type="button"
                                            onclick={() => handleRevokeToken(token.id)}
                                            class="cursor-pointer rounded-md border border-rose-500/40 bg-rose-500/15 px-2.5 py-1.5 text-xs font-medium text-rose-200 hover:bg-rose-500/25"
                                        >
                                            Confirm
                                        </button>
                                        <button
                                            type="button"
                                            onclick={() => (confirmingTokenId = null)}
                                            class="cursor-pointer rounded-md border border-zinc-800 px-2.5 py-1.5 text-xs text-zinc-300 hover:border-zinc-700"
                                        >
                                            Cancel
                                        </button>
                                    </div>
                                {:else}
                                    <button
                                        type="button"
                                        onclick={() => (confirmingTokenId = token.id)}
                                        class="cursor-pointer rounded-md border border-zinc-800 px-2.5 py-1.5 text-xs text-zinc-300 transition hover:border-rose-500/40 hover:text-rose-200"
                                    >
                                        Revoke
                                    </button>
                                {/if}
                            </li>
                        {/each}
                    </ul>
                {/if}
            </section>
        {/if}
    </main>
</div>
