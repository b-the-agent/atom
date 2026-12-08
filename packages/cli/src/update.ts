import { createHash } from 'node:crypto';
import { access, constants, realpath, rename, rm, writeFile } from 'node:fs/promises';
import { basename, dirname, join } from 'node:path';
import { gunzipSync } from 'node:zlib';
import { parseArgs } from './args.js';
import { resolveConfig } from './config.js';

declare const ATOM_CLI_BUILD: string | undefined;

/** Set by `bun run build:release`; undefined when running from source. */
export const CLI_BUILD: string | undefined =
  typeof ATOM_CLI_BUILD === 'string' ? ATOM_CLI_BUILD : undefined;

export interface Manifest {
  build: string;
  targets: Record<string, { path: string; sha256: string }>;
}

export interface UpdateOptions {
  url: string;
  current: string;
  execPath: string;
  target?: string;
  fetchImpl?: typeof fetch;
  checkTimeoutMs?: number;
  downloadTimeoutMs?: number;
  onDownload?: (build: string) => void;
}

export type UpdateResult =
  | { status: 'current'; build: string }
  | { status: 'updated'; from: string; to: string };

/** Raised once a newer build is known, so callers can tell a failed install from an unreachable server. */
export class InstallError extends Error {}

export function currentTarget(): string {
  return `${process.platform}-${process.arch}`;
}

/**
 * Replaces the binary at execPath with the server's build when it differs.
 * The server is the source of truth, so a rolled-back deploy rolls the CLI back too.
 */
export async function update(opts: UpdateOptions): Promise<UpdateResult> {
  const fetchImpl = opts.fetchImpl ?? fetch;
  const base = `${opts.url.replace(/\/+$/, '')}/cli/`;

  const res = await fetchImpl(`${base}manifest.json`, {
    signal: AbortSignal.timeout(opts.checkTimeoutMs ?? 3000),
    headers: { 'cache-control': 'no-cache' },
  });
  if (!res.ok) {
    throw new Error(`update check failed: HTTP ${res.status}`);
  }
  const manifest = (await res.json()) as Manifest;
  if (manifest.build === opts.current) {
    return { status: 'current', build: opts.current };
  }

  const target = opts.target ?? currentTarget();
  const asset = manifest.targets[target];
  if (!asset) {
    throw new InstallError(`the server has no atom build for ${target}`);
  }

  // Check before downloading, so an install we can't replace doesn't fetch the build on every run.
  const execPath = await realpath(opts.execPath);
  try {
    await access(dirname(execPath), constants.W_OK);
  } catch {
    throw new InstallError(`${dirname(execPath)} is not writable; reinstall atom somewhere you own`);
  }

  opts.onDownload?.(manifest.build);
  let gz: Uint8Array;
  try {
    const download = await fetchImpl(new URL(asset.path, base), {
      signal: AbortSignal.timeout(opts.downloadTimeoutMs ?? 120_000),
    });
    if (!download.ok) throw new Error(`HTTP ${download.status}`);
    gz = new Uint8Array(await download.arrayBuffer());
  } catch (err) {
    throw new InstallError(`download failed: ${err instanceof Error ? err.message : String(err)}`);
  }
  if (createHash('sha256').update(gz).digest('hex') !== asset.sha256) {
    throw new InstallError('downloaded build failed its checksum');
  }

  // Renaming a new file over the binary keeps a running copy intact and
  // gives macOS a fresh inode, so it doesn't reuse the old code signature.
  const tmp = join(dirname(execPath), `.${basename(execPath)}.${process.pid}.download`);
  try {
    await writeFile(tmp, gunzipSync(gz), { mode: 0o755 });
    await rename(tmp, execPath);
  } catch (err) {
    await rm(tmp, { force: true });
    throw new InstallError(
      `could not replace ${execPath}: ${err instanceof Error ? err.message : String(err)}`,
    );
  }

  return { status: 'updated', from: opts.current, to: manifest.build };
}

/**
 * Brings a released binary up to the server's build before a command runs.
 * Returns true when the binary changed and the command should run again on it.
 */
export async function autoUpdate(
  argv: string[],
  env: Record<string, string | undefined>,
  stderr: (text: string) => void,
): Promise<boolean> {
  if (!CLI_BUILD || env.ATOM_NO_UPDATE) return false;

  if (parseArgs(argv).positionals[0] === 'update') return false;

  // Only the server atom is configured for may replace it, and only over
  // HTTPS: a one-off --url, or anyone on a plain-HTTP path, must not install code.
  const config = await resolveConfig({ env });
  if (!config.url.startsWith('https://')) return false;

  try {
    const result = await update({
      url: config.url,
      current: CLI_BUILD,
      execPath: process.execPath,
      checkTimeoutMs: 1500,
      downloadTimeoutMs: 30_000,
      onDownload: (build) => stderr(`atom: downloading build ${build}…\n`),
    });
    if (result.status === 'updated') {
      stderr(`atom updated to build ${result.to}\n`);
      return true;
    }
  } catch (err) {
    // An unreachable server shouldn't get in the way of the command itself.
    if (err instanceof InstallError) {
      stderr(`atom: auto-update skipped: ${err.message}\n`);
    }
  }
  return false;
}
