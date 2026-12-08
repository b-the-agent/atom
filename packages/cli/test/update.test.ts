import { afterAll, beforeAll, describe, expect, it } from 'bun:test';
import { createHash } from 'node:crypto';
import { chmod, mkdir, mkdtemp, readFile, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import type { Server } from 'bun';
import { InstallError, update } from '../src/update.js';

const newBinary = new TextEncoder().encode('#!/bin/sh\necho new\n');
const gz = Bun.gzipSync(newBinary);
let checksum = createHash('sha256').update(gz).digest('hex');

let server: Server<unknown>;
let url: string;
let dir: string;

beforeAll(async () => {
  dir = await mkdtemp(join(tmpdir(), 'atom-update-test-'));
  server = Bun.serve({
    port: 0,
    hostname: '127.0.0.1',
    fetch(req) {
      const { pathname } = new URL(req.url);
      if (pathname === '/cli/manifest.json') {
        return Response.json({
          build: 'new',
          targets: { 'test-x64': { path: 'atom-test-x64.gz', sha256: checksum } },
        });
      }
      if (pathname === '/cli/atom-test-x64.gz') return new Response(gz);
      return new Response('not found', { status: 404 });
    },
  });
  url = `http://127.0.0.1:${server.port}`;
});

afterAll(async () => {
  server.stop(true);
  await rm(dir, { recursive: true, force: true });
});

describe('self-update', () => {
  it('replaces an outdated binary with the server build and leaves a current one alone', async () => {
    const execPath = join(dir, 'atom');
    await writeFile(execPath, 'old', { mode: 0o755 });

    const result = await update({ url, current: 'old', execPath, target: 'test-x64' });
    expect(result).toEqual({ status: 'updated', from: 'old', to: 'new' });
    expect(new Uint8Array(await readFile(execPath))).toEqual(newBinary);
    expect((await stat(execPath)).mode & 0o777).toBe(0o755);

    expect(await update({ url, current: 'new', execPath, target: 'test-x64' })).toEqual({
      status: 'current',
      build: 'new',
    });
  });

  it('refuses an install it cannot replace before downloading anything', async () => {
    const locked = join(dir, 'locked');
    await mkdir(locked);
    const execPath = join(locked, 'atom');
    await writeFile(execPath, 'old', { mode: 0o755 });
    await chmod(locked, 0o555);
    let downloaded = false;
    try {
      await expect(
        update({ url, current: 'old', execPath, target: 'test-x64', onDownload: () => (downloaded = true) }),
      ).rejects.toBeInstanceOf(InstallError);
    } finally {
      await chmod(locked, 0o755);
    }
    expect(downloaded).toBe(false);
    expect(await readFile(execPath, 'utf8')).toBe('old');
  });

  it('keeps the old binary when the download fails its checksum', async () => {
    const execPath = join(dir, 'atom-tampered');
    await writeFile(execPath, 'old', { mode: 0o755 });
    const good = checksum;
    checksum = '0'.repeat(64);
    try {
      await expect(update({ url, current: 'old', execPath, target: 'test-x64' })).rejects.toBeInstanceOf(
        InstallError,
      );
    } finally {
      checksum = good;
    }
    expect(await readFile(execPath, 'utf8')).toBe('old');
  });
});
