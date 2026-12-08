<script lang="ts">
    import { uploadFirmwareRelease } from '@/lib/api';
    import { formatBytes } from '@/lib/format';
    import type { FirmwareRelease } from '@/types/deviceos';

    type Props = {
        open: boolean;
        apiToken: string;
        fleets: string[];
        defaultFleet?: string;
        onClose: () => void;
        onUploaded: (release: FirmwareRelease) => void;
    };

    let {
        open,
        apiToken,
        fleets,
        defaultFleet = 'default',
        onClose,
        onUploaded,
    }: Props = $props();

    let selectedFile = $state<File | null>(null);
    let version = $state('');
    let platform = $state('esp32');
    let fleet = $state('default');
    let notes = $state('');
    let dragOver = $state(false);
    let submitting = $state(false);
    let error = $state<string | null>(null);
    let fileInputEl = $state<HTMLInputElement | null>(null);

    $effect(() => {
        if (open) {
            fleet = defaultFleet || 'default';
        }
    });

    function resetAndClose() {
        selectedFile = null;
        version = '';
        platform = 'esp32';
        fleet = defaultFleet || 'default';
        notes = '';
        dragOver = false;
        error = null;
        if (fileInputEl) {
            fileInputEl.value = '';
        }
        onClose();
    }

    function handleKeydown(e: KeyboardEvent) {
        if (open && e.key === 'Escape' && !submitting) {
            resetAndClose();
        }
    }

    function pickFile(file: File | null) {
        selectedFile = file;
        error = null;
        if (file && !version.trim()) {
            const match = file.name.match(/v?(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)/);
            if (match) {
                version = match[1];
            }
        }
    }

    function handleFileChange(e: Event) {
        const input = e.currentTarget as HTMLInputElement;
        pickFile(input.files?.[0] ?? null);
    }

    function handleDrop(e: DragEvent) {
        e.preventDefault();
        dragOver = false;
        const file = e.dataTransfer?.files?.[0] ?? null;
        if (file) {
            pickFile(file);
        }
    }

    async function handleSubmit(e: SubmitEvent) {
        e.preventDefault();
        if (!selectedFile) {
            error = 'Select a firmware binary (.bin) file to upload.';
            return;
        }
        const trimmedVersion = version.trim();
        if (!trimmedVersion) {
            error = 'Firmware version is required (e.g. 1.2.0).';
            return;
        }

        submitting = true;
        error = null;

        try {
            const response = await uploadFirmwareRelease(apiToken, {
                file: selectedFile,
                version: trimmedVersion,
                platform: platform.trim() || 'esp32',
                fleet: fleet.trim() || 'default',
                notes: notes.trim(),
            });
            onUploaded(response.release);
            resetAndClose();
        } catch (err) {
            error = err instanceof Error ? err.message : 'Failed to upload firmware release';
        } finally {
            submitting = false;
        }
    }
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
    <div
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
        role="dialog"
        aria-modal="true"
        aria-labelledby="upload-release-title"
    >
        <div class="w-full max-w-xl rounded-xl border border-zinc-800 bg-zinc-950 shadow-2xl overflow-hidden">
            <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-4 bg-zinc-900/80">
                <div>
                    <p class="font-mono text-[10px] uppercase tracking-widest text-cyan-400">
                        OTA Firmware Registry
                    </p>
                    <h2 id="upload-release-title" class="mt-0.5 text-base font-semibold text-zinc-100">
                        Upload Firmware Release
                    </h2>
                </div>
                <button
                    type="button"
                    disabled={submitting}
                    onclick={resetAndClose}
                    aria-label="Close modal"
                    class="rounded-md border border-zinc-800 px-2 py-1 text-xs text-zinc-400 hover:border-zinc-700 hover:text-zinc-200 disabled:opacity-50 cursor-pointer"
                >
                    ESC
                </button>
            </div>

            <form onsubmit={handleSubmit} class="p-5 space-y-4">
                <div>
                    <label for="fw-file" class="block text-xs font-medium text-zinc-300">
                        Firmware Binary (.bin)
                    </label>
                    <div
                        role="region"
                        aria-label="Firmware binary dropzone"
                        ondragover={(e) => {
                            e.preventDefault();
                            dragOver = true;
                        }}
                        ondragleave={() => (dragOver = false)}
                        ondrop={handleDrop}
                        class={`mt-1.5 rounded-lg border border-dashed p-4 text-center transition ${
                            dragOver
                                ? 'border-cyan-400 bg-cyan-500/10'
                                : selectedFile
                                  ? 'border-emerald-500/40 bg-emerald-500/5'
                                  : 'border-zinc-700 bg-zinc-900/60 hover:border-zinc-600'
                        }`}
                    >
                        <input
                            bind:this={fileInputEl}
                            id="fw-file"
                            type="file"
                            accept=".bin,application/octet-stream"
                            onchange={handleFileChange}
                            class="sr-only"
                        />
                        {#if selectedFile}
                            <div class="flex items-center justify-between gap-3 text-left">
                                <div class="min-w-0">
                                    <p class="truncate font-mono text-xs font-medium text-emerald-300">
                                        {selectedFile.name}
                                    </p>
                                    <p class="mt-0.5 font-mono text-[11px] text-zinc-400">
                                        {formatBytes(selectedFile.size)}
                                    </p>
                                </div>
                                <button
                                    type="button"
                                    onclick={() => fileInputEl?.click()}
                                    class="shrink-0 rounded-md border border-zinc-700 bg-zinc-900 px-2.5 py-1 font-mono text-[11px] text-zinc-300 hover:border-zinc-600 hover:text-zinc-100 cursor-pointer"
                                >
                                    Change
                                </button>
                            </div>
                        {:else}
                            <p class="font-mono text-xs text-zinc-300">
                                Drop a <span class="text-cyan-300">.bin</span> firmware image here, or
                                <button
                                    type="button"
                                    onclick={() => fileInputEl?.click()}
                                    class="text-cyan-400 underline underline-offset-2 hover:text-cyan-300 cursor-pointer"
                                >
                                    browse files
                                </button>
                            </p>
                            <p class="mt-1 font-mono text-[11px] text-zinc-500">
                                SHA-256 digest is verified automatically by the control plane
                            </p>
                        {/if}
                    </div>
                </div>

                <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
                    <div>
                        <label for="fw-version" class="block text-xs font-medium text-zinc-300">
                            Version
                        </label>
                        <input
                            id="fw-version"
                            type="text"
                            bind:value={version}
                            required
                            placeholder="1.2.0"
                            class="mt-1.5 w-full rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                        />
                    </div>

                    <div>
                        <label for="fw-platform" class="block text-xs font-medium text-zinc-300">
                            Platform
                        </label>
                        <input
                            id="fw-platform"
                            type="text"
                            list="release-platform-suggestions"
                            bind:value={platform}
                            required
                            placeholder="esp32"
                            class="mt-1.5 w-full rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                        />
                        <datalist id="release-platform-suggestions">
                            <option value="esp32"></option>
                            <option value="esp32-s3"></option>
                            <option value="node-virtual"></option>
                            <option value="linux-arm64"></option>
                            <option value="linux-amd64"></option>
                            <option value="raspberry-pi"></option>
                        </datalist>
                    </div>

                    <div>
                        <label for="fw-fleet" class="block text-xs font-medium text-zinc-300">
                            Target Fleet
                        </label>
                        <input
                            id="fw-fleet"
                            type="text"
                            list="release-fleet-suggestions"
                            bind:value={fleet}
                            placeholder="default"
                            class="mt-1.5 w-full rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                        />
                        <datalist id="release-fleet-suggestions">
                            <option value="default"></option>
                            {#each fleets as f (f)}
                                <option value={f}></option>
                            {/each}
                        </datalist>
                    </div>
                </div>

                <div>
                    <label for="fw-notes" class="block text-xs font-medium text-zinc-300">
                        Release Notes
                    </label>
                    <textarea
                        id="fw-notes"
                        rows="3"
                        bind:value={notes}
                        placeholder="Changelog, fixes, or hardware compatibility notes…"
                        class="mt-1.5 w-full rounded-lg border border-zinc-800 bg-zinc-900 px-3 py-2 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-cyan-500/60 focus:outline-none"
                    ></textarea>
                </div>

                {#if error}
                    <p class="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
                        {error}
                    </p>
                {/if}

                <div class="flex items-center justify-end gap-2 pt-2 border-t border-zinc-800/80">
                    <button
                        type="button"
                        disabled={submitting}
                        onclick={resetAndClose}
                        class="rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-2 text-xs font-medium text-zinc-300 hover:bg-zinc-800 disabled:opacity-50 cursor-pointer"
                    >
                        Cancel
                    </button>
                    <button
                        type="submit"
                        disabled={submitting || !selectedFile}
                        class="rounded-lg bg-cyan-400 px-4 py-2 text-xs font-semibold text-zinc-950 transition hover:bg-cyan-300 disabled:opacity-50 cursor-pointer"
                    >
                        {submitting ? 'Uploading…' : 'Upload Release'}
                    </button>
                </div>
            </form>
        </div>
    </div>
{/if}
