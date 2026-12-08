<script lang="ts">
    import { createDevice } from '@/lib/api';
    import { copyToClipboard } from '@/lib/format';
    import type { CreateDeviceResponse, Device } from '@/types/deviceos';

    type Props = {
        open: boolean;
        apiToken: string;
        fleets: string[];
        onClose: () => void;
        onCreated: (device: Device) => void;
    };

    let { open, apiToken, fleets, onClose, onCreated }: Props = $props();

    let name = $state('');
    let fleet = $state('default');
    let platform = $state('node-virtual');
    let firmwareVersion = $state('1.0.0');
    let submitting = $state(false);
    let error = $state<string | null>(null);
    let created = $state<CreateDeviceResponse | null>(null);
    let activeSnippet = $state<'sdk' | 'curl'>('sdk');
    let copiedToken = $state(false);
    let copiedSnippet = $state(false);

    const origin = $derived(typeof window !== 'undefined' ? window.location.origin : 'http://localhost:8000');

    const sdkSnippet = $derived.by(() => {
        if (!created) {
            return '';
        }
        return `import { DeviceOS } from '@diy-deviceos/sdk';

const client = new DeviceOS({
  baseUrl: '${origin}',
  token: '${created.token}',
});

const device = await client.connectDevice({
  firmwareVersion: '${created.device.firmware_version}',
  variables: { status: 'ready' },
  functions: {
    ping: async (arg) => ({ ok: true, echo: arg }),
  },
});

await device.publish('device/boot', { uid: '${created.device.uid}' });`;
    });

    const curlSnippet = $derived.by(() => {
        if (!created) {
            return '';
        }
        return `curl -X POST '${origin}/api/v1/events' \\
  -H 'Authorization: Bearer ${created.token}' \\
  -H 'Content-Type: application/json' \\
  -d '{"name":"device/boot","data":"{\\"uid\\":\\"${created.device.uid}\\"}","fleet":"${created.device.fleet}"}'`;
    });

    function resetAndClose() {
        name = '';
        fleet = 'default';
        platform = 'node-virtual';
        firmwareVersion = '1.0.0';
        error = null;
        created = null;
        copiedToken = false;
        copiedSnippet = false;
        onClose();
    }

    function handleKeydown(e: KeyboardEvent) {
        if (open && e.key === 'Escape') {
            resetAndClose();
        }
    }

    async function handleSubmit(e: SubmitEvent) {
        e.preventDefault();
        const trimmedName = name.trim();
        if (!trimmedName) {
            error = 'Device name is required.';
            return;
        }

        submitting = true;
        error = null;

        try {
            const response = await createDevice(apiToken, {
                name: trimmedName,
                fleet: fleet.trim() || 'default',
                platform: platform.trim() || 'node-virtual',
                firmware_version: firmwareVersion.trim() || '1.0.0',
            });
            created = response;
            onCreated(response.device);
        } catch (err) {
            error = err instanceof Error ? err.message : 'Failed to register device';
        } finally {
            submitting = false;
        }
    }

    async function handleCopyToken() {
        if (!created) {
            return;
        }
        copiedToken = await copyToClipboard(created.token);
        if (copiedToken) {
            setTimeout(() => {
                copiedToken = false;
            }, 2000);
        }
    }

    async function handleCopySnippet() {
        const text = activeSnippet === 'sdk' ? sdkSnippet : curlSnippet;
        copiedSnippet = await copyToClipboard(text);
        if (copiedSnippet) {
            setTimeout(() => {
                copiedSnippet = false;
            }, 2000);
        }
    }
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
    <div
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
        role="dialog"
        aria-modal="true"
        aria-labelledby="register-device-title"
    >
        <div class="w-full max-w-xl rounded-xl border border-zinc-800 bg-zinc-950 shadow-2xl overflow-hidden">
            <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-4 bg-zinc-900/80">
                <div>
                    <p class="font-mono text-[10px] uppercase tracking-widest text-cyan-400">
                        Device Provisioning
                    </p>
                    <h2 id="register-device-title" class="mt-0.5 text-base font-semibold text-zinc-100">
                        {created ? 'Device Registered' : 'Register New Device'}
                    </h2>
                </div>
                <button
                    type="button"
                    onclick={resetAndClose}
                    aria-label="Close modal"
                    class="rounded-md border border-zinc-800 px-2 py-1 text-xs text-zinc-400 hover:border-zinc-700 hover:text-zinc-200 cursor-pointer"
                >
                    ESC
                </button>
            </div>

            {#if !created}
                <form onsubmit={handleSubmit} class="p-5 space-y-4">
                    <div>
                        <label for="dev-name" class="block text-xs font-medium text-zinc-300">
                            Device Name
                        </label>
                        <input
                            id="dev-name"
                            type="text"
                            bind:value={name}
                            required
                            placeholder="e.g. greenhouse-sensor-01"
                            class="mt-1.5 w-full rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                        />
                    </div>

                    <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
                        <div>
                            <label for="dev-fleet" class="block text-xs font-medium text-zinc-300">
                                Fleet
                            </label>
                            <input
                                id="dev-fleet"
                                type="text"
                                list="fleet-suggestions"
                                bind:value={fleet}
                                placeholder="default"
                                class="mt-1.5 w-full rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                            />
                            <datalist id="fleet-suggestions">
                                <option value="default"></option>
                                {#each fleets as f (f)}
                                    <option value={f}></option>
                                {/each}
                            </datalist>
                        </div>

                        <div>
                            <label for="dev-platform" class="block text-xs font-medium text-zinc-300">
                                Platform
                            </label>
                            <select
                                id="dev-platform"
                                bind:value={platform}
                                class="mt-1.5 w-full rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 font-mono text-xs text-zinc-100 focus:border-cyan-500/60 focus:outline-none"
                            >
                                <option value="node-virtual">node-virtual</option>
                                <option value="linux-arm64">linux-arm64</option>
                                <option value="linux-amd64">linux-amd64</option>
                                <option value="raspberry-pi">raspberry-pi</option>
                                <option value="esp32">esp32</option>
                                <option value="macos-arm64">macos-arm64</option>
                                <option value="browser">browser</option>
                            </select>
                        </div>
                    </div>

                    <div>
                        <label for="dev-fw" class="block text-xs font-medium text-zinc-300">
                            Firmware Version
                        </label>
                        <input
                            id="dev-fw"
                            type="text"
                            bind:value={firmwareVersion}
                            placeholder="1.0.0"
                            class="mt-1.5 w-full rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                        />
                    </div>

                    {#if error}
                        <p class="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
                            {error}
                        </p>
                    {/if}

                    <div class="flex items-center justify-end gap-2 pt-2 border-t border-zinc-800/80">
                        <button
                            type="button"
                            onclick={resetAndClose}
                            class="rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-2 text-xs font-medium text-zinc-300 hover:bg-zinc-800 cursor-pointer"
                        >
                            Cancel
                        </button>
                        <button
                            type="submit"
                            disabled={submitting}
                            class="rounded-lg bg-cyan-400 px-4 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:opacity-50 cursor-pointer"
                        >
                            {submitting ? 'Provisioning…' : 'Provision Device'}
                        </button>
                    </div>
                </form>
            {:else}
                <div class="p-5 space-y-4">
                    <div class="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3.5">
                        <div class="flex items-center justify-between gap-2">
                            <p class="font-mono text-[11px] font-semibold uppercase tracking-wider text-amber-300">
                                One-Time Device Token
                            </p>
                            <button
                                type="button"
                                onclick={handleCopyToken}
                                class="rounded-md border border-amber-400/40 bg-amber-400/15 px-2.5 py-1 font-mono text-[11px] font-medium text-amber-200 hover:bg-amber-400/25 cursor-pointer"
                            >
                                {copiedToken ? 'Copied!' : 'Copy Token'}
                            </button>
                        </div>
                        <p class="mt-1 text-xs text-amber-200/80">
                            Save this token now — it will not be displayed again.
                        </p>
                        <code class="mt-2 block break-all rounded-md border border-zinc-800 bg-zinc-950 px-3 py-2 font-mono text-xs text-cyan-300">
                            {created.token}
                        </code>
                    </div>

                    <div class="grid grid-cols-3 gap-2 rounded-lg border border-zinc-800 bg-zinc-900/60 p-3 font-mono text-xs">
                        <div>
                            <span class="block text-[10px] uppercase text-zinc-500">Name</span>
                            <span class="text-zinc-100">{created.device.name}</span>
                        </div>
                        <div>
                            <span class="block text-[10px] uppercase text-zinc-500">UID</span>
                            <span class="text-zinc-300">{created.device.uid}</span>
                        </div>
                        <div>
                            <span class="block text-[10px] uppercase text-zinc-500">Fleet</span>
                            <span class="text-cyan-300">{created.device.fleet}</span>
                        </div>
                    </div>

                    <div>
                        <div class="flex items-center justify-between">
                            <div class="flex items-center gap-1">
                                <button
                                    type="button"
                                    onclick={() => (activeSnippet = 'sdk')}
                                    class={`rounded-md px-2.5 py-1 font-mono text-xs transition cursor-pointer ${
                                        activeSnippet === 'sdk'
                                            ? 'bg-zinc-800 text-cyan-300'
                                            : 'text-zinc-400 hover:text-zinc-200'
                                    }`}
                                >
                                    TypeScript SDK
                                </button>
                                <button
                                    type="button"
                                    onclick={() => (activeSnippet = 'curl')}
                                    class={`rounded-md px-2.5 py-1 font-mono text-xs transition cursor-pointer ${
                                        activeSnippet === 'curl'
                                            ? 'bg-zinc-800 text-cyan-300'
                                            : 'text-zinc-400 hover:text-zinc-200'
                                    }`}
                                >
                                    curl
                                </button>
                            </div>
                            <button
                                type="button"
                                onclick={handleCopySnippet}
                                class="rounded-md border border-zinc-800 bg-zinc-900 px-2.5 py-1 font-mono text-[11px] text-zinc-300 hover:border-zinc-700 hover:text-zinc-100 cursor-pointer"
                            >
                                {copiedSnippet ? 'Copied!' : 'Copy Snippet'}
                            </button>
                        </div>

                        <pre class="telemetry-scroll mt-2 max-h-56 overflow-auto rounded-lg border border-zinc-800 bg-zinc-900/90 p-3 font-mono text-[11px] leading-relaxed text-zinc-200">{activeSnippet === 'sdk' ? sdkSnippet : curlSnippet}</pre>
                    </div>

                    <div class="flex items-center justify-end gap-2 pt-2 border-t border-zinc-800/80">
                        <button
                            type="button"
                            onclick={resetAndClose}
                            class="rounded-lg bg-zinc-100 px-4 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-white cursor-pointer"
                        >
                            Done
                        </button>
                    </div>
                </div>
            {/if}
        </div>
    </div>
{/if}
