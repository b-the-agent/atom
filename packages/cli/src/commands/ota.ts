import { readdir, readFile, stat } from 'node:fs/promises';
import { basename, join, resolve } from 'node:path';
import type { OtaDeployment, OtaStatusEvent } from '@atom/sdk';
import { getFlag, hasFlag } from '../args.js';
import type { CommandContext } from '../context.js';
import {
  formatBytes,
  formatOtaStatus,
  formatRelativeTime,
  formatTable,
  renderProgressBar,
} from '../format.js';
import { resolveDevice } from '../resolve.js';

function isTerminalStatus(status: string): boolean {
  return status === 'succeeded' || status === 'failed';
}

async function watchDeployments(
  ctx: CommandContext,
  deploymentIds: number[],
): Promise<Map<number, OtaStatusEvent>> {
  const client = ctx.requireClient();
  const targetSet = new Set(deploymentIds);
  const latest = new Map<number, OtaStatusEvent>();
  const s = ctx.style;

  if (targetSet.size === 0) {
    return latest;
  }

  const controller = new AbortController();
  const onSigInt = (): void => controller.abort();
  const onExternalAbort = (): void => controller.abort();
  if (ctx.signal) {
    if (ctx.signal.aborted) controller.abort();
    else ctx.signal.addEventListener('abort', onExternalAbort, { once: true });
  }
  process.once('SIGINT', onSigInt);

  try {
    await new Promise<void>((resolveDone) => {
      const checkDone = (): void => {
        for (const id of targetSet) {
          const ev = latest.get(id);
          if (!ev || !isTerminalStatus(ev.status)) {
            return;
          }
        }
        resolveDone();
      };

      const unsub = client.onOtaStatus((ev) => {
        if (!targetSet.has(ev.deployment_id)) {
          return;
        }
        latest.set(ev.deployment_id, ev);

        if (ctx.json) {
          ctx.stdout(`${JSON.stringify(ev)}\n`);
        } else if (targetSet.size === 1) {
          const line = renderProgressBar(ev.progress, ev.status, s);
          const errSuffix = ev.error ? ` ${s.red(ev.error)}` : '';
          if (ctx.isTTY) {
            ctx.stdout(`\r\x1b[2K${line}${errSuffix}`);
            if (isTerminalStatus(ev.status)) {
              ctx.stdout('\n');
            }
          } else {
            ctx.stdout(`${line}${errSuffix}\n`);
          }
        } else {
          const errSuffix = ev.error ? ` ${s.red(ev.error)}` : '';
          ctx.stdout(
            `device=#${ev.device_id} deploy=#${ev.deployment_id} ${renderProgressBar(ev.progress, ev.status, s, 20)}${errSuffix}\n`,
          );
        }

        checkDone();
      });

      const onAbort = (): void => {
        unsub();
        resolveDone();
      };

      if (controller.signal.aborted) {
        onAbort();
        return;
      }
      controller.signal.addEventListener('abort', onAbort, { once: true });
    });
  } finally {
    process.off('SIGINT', onSigInt);
    ctx.signal?.removeEventListener('abort', onExternalAbort);
    client.disconnect();
  }

  return latest;
}

export async function runOtaCommand(ctx: CommandContext): Promise<number> {
  const sub = ctx.args.positionals[1];
  if (!sub) {
    throw new Error(
      'Usage: atom ota <upload|releases|status|flash|apply|rollout|build-and-flash> ...',
    );
  }

  switch (sub) {
    case 'upload':
      return await runOtaUpload(ctx);
    case 'releases':
      return await runOtaReleases(ctx);
    case 'status':
      return await runOtaStatus(ctx);
    case 'flash':
      return await runOtaFlash(ctx);
    case 'apply':
      return await runOtaApply(ctx);
    case 'rollout':
      return await runOtaRollout(ctx);
    case 'build-and-flash':
      return await runOtaBuildAndFlash(ctx);
    default:
      throw new Error(
        `Unknown ota subcommand "${sub}". Use: upload, releases, status, flash, apply, rollout, build-and-flash.`,
      );
  }
}

async function runOtaUpload(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const filePath = ctx.args.positionals[2];
  const version = getFlag(ctx.args, 'version');
  if (!filePath || !version) {
    throw new Error(
      'Usage: atom ota upload <file.bin> --version <v> [--platform esp32-cyd] [--fleet default] [--notes "..."]',
    );
  }

  const platform = getFlag(ctx.args, 'platform') ?? 'esp32-cyd';
  const fleet = getFlag(ctx.args, 'fleet') ?? 'default';
  const notes = getFlag(ctx.args, 'notes');

  const bytes = await readFile(filePath);
  const release = await client.releases.upload({
    file: new Uint8Array(bytes),
    filename: basename(filePath),
    version,
    platform,
    fleet,
    ...(notes ? { notes } : {}),
  });

  if (ctx.json) {
    ctx.printJson({ release });
    return 0;
  }

  const s = ctx.style;
  ctx.stdout(
    `${s.green('✓')} Uploaded release ${s.bold(release.version)} (id=${release.id}, uid=${release.uid})\n`,
  );
  ctx.stdout(
    `  File:     ${release.filename} (${formatBytes(release.size_bytes)})\n`,
  );
  ctx.stdout(`  Platform: ${release.platform}  Fleet: ${release.fleet}\n`);
  ctx.stdout(`  SHA-256:  ${s.dim(release.sha256)}\n`);
  return 0;
}

async function runOtaReleases(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const action = ctx.args.positionals[2] ?? 'list';
  const s = ctx.style;

  if (action === 'delete' || action === 'rm') {
    const id = ctx.args.positionals[3];
    if (!id) {
      throw new Error('Usage: atom ota releases delete <id>');
    }
    await client.releases.delete(id);
    if (ctx.json) {
      ctx.printJson({ deleted: true, id: Number(id) || id });
    } else {
      ctx.stdout(`${s.green('✓')} Deleted release ${id}\n`);
    }
    return 0;
  }

  if (action !== 'list' && action !== 'ls') {
    throw new Error(
      `Unknown ota releases action "${action}". Use: list, delete <id>.`,
    );
  }

  const fleet = getFlag(ctx.args, 'fleet');
  const platform = getFlag(ctx.args, 'platform');
  const releases = await client.releases.list({
    ...(fleet ? { fleet } : {}),
    ...(platform ? { platform } : {}),
  });

  if (ctx.json) {
    ctx.printJson({ releases });
    return 0;
  }
  if (releases.length === 0) {
    ctx.stdout(`${s.dim('No firmware releases found.')}\n`);
    return 0;
  }
  ctx.stdout(
    formatTable(
      ['ID', 'VERSION', 'PLATFORM', 'FLEET', 'SIZE', 'SHA256', 'CREATED'],
      releases.map((r) => [
        String(r.id),
        s.bold(s.cyan(r.version)),
        r.platform,
        r.fleet,
        formatBytes(r.size_bytes),
        s.dim(r.sha256.slice(0, 12)),
        formatRelativeTime(r.created_at),
      ]),
      s,
    ) + '\n',
  );
  return 0;
}

async function runOtaStatus(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const deviceRef = getFlag(ctx.args, 'device', 'device-id');
  const releaseStr = getFlag(ctx.args, 'release', 'release-id');
  const limitStr = getFlag(ctx.args, 'limit');
  const s = ctx.style;

  let deployments: OtaDeployment[];
  if (deviceRef && !releaseStr && !limitStr) {
    const dev = await resolveDevice(client, deviceRef);
    deployments = await client.ota.forDevice(dev.id);
  } else {
    let device_id: number | undefined;
    if (deviceRef) {
      const dev = await resolveDevice(client, deviceRef);
      device_id = dev.id;
    }
    deployments = await client.ota.list({
      ...(device_id !== undefined ? { device_id } : {}),
      ...(releaseStr ? { release_id: Number(releaseStr) } : {}),
      ...(limitStr ? { limit: Number(limitStr) } : {}),
    });
  }

  if (ctx.json) {
    ctx.printJson({ deployments });
    return 0;
  }
  if (deployments.length === 0) {
    ctx.stdout(`${s.dim('No OTA deployments found.')}\n`);
    return 0;
  }
  ctx.stdout(
    formatTable(
      ['ID', 'DEVICE', 'RELEASE', 'STATUS', 'PROGRESS', 'ERROR', 'UPDATED'],
      deployments.map((d) => [
        String(d.id),
        `#${d.device_id}`,
        `#${d.release_id}`,
        formatOtaStatus(d.status, s),
        `${d.progress}%`,
        d.error_message
          ? d.status === 'staged'
            ? s.yellow(d.error_message)
            : s.red(d.error_message)
          : s.dim('—'),
        formatRelativeTime(d.updated_at),
      ]),
      s,
    ) + '\n',
  );
  return 0;
}

async function runOtaFlash(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const deviceRef = ctx.args.positionals[2];
  const releaseIdStr = ctx.args.positionals[3];
  if (!deviceRef || !releaseIdStr) {
    throw new Error(
      'Usage: atom ota flash <device> <release-id> [--force] [--watch]',
    );
  }
  const releaseId = Number(releaseIdStr);
  if (!Number.isInteger(releaseId) || releaseId <= 0) {
    throw new Error(`Invalid release ID: "${releaseIdStr}"`);
  }

  const watch = hasFlag(ctx.args, 'watch');
  const dev = await resolveDevice(client, deviceRef);
  const res = await client.ota.deployToDevice(
    dev.id,
    releaseId,
    hasFlag(ctx.args, 'force') ? { force: true } : undefined,
  );
  const s = ctx.style;

  if (!watch) {
    if (ctx.json) {
      ctx.printJson(res);
    } else {
      ctx.stdout(
        `${s.green('✓')} OTA deployment #${res.deployment.id} created for ${s.bold(dev.name)} (release #${releaseId}, dispatched=${res.dispatched})\n`,
      );
    }
    return 0;
  }

  if (!ctx.json) {
    ctx.stdout(
      `${s.cyan('→')} Flashing ${s.bold(dev.name)} with release #${releaseId} (deployment #${res.deployment.id})...\n`,
    );
  }

  const results = await watchDeployments(ctx, [res.deployment.id]);
  const final = results.get(res.deployment.id);
  if (final?.status === 'failed') {
    return 1;
  }
  return 0;
}

async function runOtaApply(ctx: CommandContext): Promise<number> {
  const id = ctx.args.positionals[2];
  if (!id) {
    throw new Error('Usage: atom ota apply <deployment-id>');
  }
  const res = await ctx.requireClient().ota.apply(id);
  if (ctx.json) {
    ctx.printJson({ deployment_id: Number(id) || id, ...res });
    return res.sent ? 0 : 1;
  }
  const s = ctx.style;
  if (!res.sent) {
    ctx.stdout(
      `${s.red('✗')} Could not reach the device for deployment #${id}; it is offline. Try again once it reconnects.\n`,
    );
    return 1;
  }
  ctx.stdout(
    `${s.green('✓')} Told the device to install staged deployment #${id} now. Follow it with ${s.dim('atom ota status')}.\n`,
  );
  return 0;
}

async function runOtaRollout(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const fleet = ctx.args.positionals[2];
  const releaseIdStr = ctx.args.positionals[3];
  if (!fleet || !releaseIdStr) {
    throw new Error(
      'Usage: atom ota rollout <fleet> <release-id> [--online-only] [--force] [--watch]',
    );
  }
  const releaseId = Number(releaseIdStr);
  if (!Number.isInteger(releaseId) || releaseId <= 0) {
    throw new Error(`Invalid release ID: "${releaseIdStr}"`);
  }

  const onlineOnly = hasFlag(ctx.args, 'online-only');
  const watch = hasFlag(ctx.args, 'watch');
  const res = await client.ota.deployToFleet(fleet, releaseId, {
    ...(onlineOnly ? { online_only: true } : {}),
    ...(hasFlag(ctx.args, 'force') ? { force: true } : {}),
  });
  const s = ctx.style;

  if (!watch) {
    if (ctx.json) {
      ctx.printJson(res);
    } else {
      ctx.stdout(
        `${s.green('✓')} Fleet rollout to ${s.bold(fleet)} (release #${releaseId}): ${res.deployments.length} deployments (${res.dispatched_count} dispatched immediately)\n`,
      );
    }
    return 0;
  }

  if (!ctx.json) {
    ctx.stdout(
      `${s.cyan('→')} Watching ${res.deployments.length} deployments in fleet ${s.bold(fleet)}...\n`,
    );
  }

  const ids = res.deployments.map((d) => d.id);
  const results = await watchDeployments(ctx, ids);
  const anyFailed = Array.from(results.values()).some(
    (ev) => ev.status === 'failed',
  );
  return anyFailed ? 1 : 0;
}

async function findFirmwareBin(
  projectDir: string,
  envName?: string,
): Promise<string> {
  const buildRoot = join(projectDir, '.pio', 'build');
  if (envName) {
    const candidate = join(buildRoot, envName, 'firmware.bin');
    await stat(candidate);
    return candidate;
  }
  const entries = await readdir(buildRoot, { withFileTypes: true });
  let bestPath: string | null = null;
  let bestMtime = 0;

  for (const entry of entries) {
    if (!entry.isDirectory()) continue;
    const candidate = join(buildRoot, entry.name, 'firmware.bin');
    try {
      const info = await stat(candidate);
      if (info.mtimeMs >= bestMtime) {
        bestMtime = info.mtimeMs;
        bestPath = candidate;
      }
    } catch {
      // No firmware.bin in this env dir
    }
  }

  if (!bestPath) {
    throw new Error(
      `Could not find .pio/build/*/firmware.bin under ${projectDir}`,
    );
  }
  return bestPath;
}

async function defaultSpawn(
  cmd: string[],
  opts?: { cwd?: string; inheritStdio?: boolean },
): Promise<{ exitCode: number; stdout: string; stderr: string }> {
  const proc = Bun.spawn(cmd, {
    cwd: opts?.cwd,
    stdout: opts?.inheritStdio ? 'inherit' : 'pipe',
    stderr: opts?.inheritStdio ? 'inherit' : 'pipe',
  });
  const [stdout, stderr, exitCode] = await Promise.all([
    opts?.inheritStdio || !proc.stdout
      ? Promise.resolve('')
      : new Response(proc.stdout).text(),
    opts?.inheritStdio || !proc.stderr
      ? Promise.resolve('')
      : new Response(proc.stderr).text(),
    proc.exited,
  ]);
  return { exitCode, stdout, stderr };
}

async function runOtaBuildAndFlash(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const deviceRef = ctx.args.positionals[2];
  if (!deviceRef) {
    throw new Error(
      'Usage: atom ota build-and-flash <device> [--project firmware/examples/esp32-cyd] [--version <v>] [--platform esp32-cyd] [--fleet default] [--force]',
    );
  }

  const projectDir = resolve(
    getFlag(ctx.args, 'project') ?? 'firmware/examples/esp32-cyd',
  );
  const envName = getFlag(ctx.args, 'env');
  const platform = getFlag(ctx.args, 'platform') ?? 'esp32-cyd';
  const fleet = getFlag(ctx.args, 'fleet') ?? 'default';
  const notes = getFlag(ctx.args, 'notes');
  const stamp = new Date()
    .toISOString()
    .replace(/[-:T]/g, '')
    .slice(0, 14);
  const version = getFlag(ctx.args, 'version') ?? `dev-${stamp}`;
  const s = ctx.style;

  const dev = await resolveDevice(client, deviceRef);

  // 1. Build with PlatformIO
  if (!ctx.json) {
    ctx.stdout(`${s.cyan('1/3')} Building firmware in ${s.dim(projectDir)}...\n`);
  }
  const pioCmd = envName ? ['pio', 'run', '-e', envName] : ['pio', 'run'];
  const spawnFn = ctx.spawnImpl ?? defaultSpawn;
  const buildRes = await spawnFn(pioCmd, {
    cwd: projectDir,
    inheritStdio: !ctx.json,
  });
  if (buildRes.exitCode !== 0) {
    throw new Error(
      `PlatformIO build failed (exit ${buildRes.exitCode})${buildRes.stderr ? `: ${buildRes.stderr.trim()}` : ''}`,
    );
  }

  // 2. Locate firmware.bin and upload
  const binPath = await findFirmwareBin(projectDir, envName);
  const bytes = await readFile(binPath);
  if (!ctx.json) {
    ctx.stdout(
      `${s.cyan('2/3')} Uploading ${basename(binPath)} (${formatBytes(bytes.byteLength)}) as ${s.bold(version)}...\n`,
    );
  }
  const release = await client.releases.upload({
    file: new Uint8Array(bytes),
    filename: basename(binPath),
    version,
    platform,
    fleet,
    ...(notes ? { notes } : {}),
  });

  // 3. Trigger OTA & watch progress
  const deployed = await client.ota.deployToDevice(
    dev.id,
    release.id,
    hasFlag(ctx.args, 'force') ? { force: true } : undefined,
  );
  if (!ctx.json) {
    ctx.stdout(
      `${s.cyan('3/3')} Flashing ${s.bold(dev.name)} (release #${release.id}, deployment #${deployed.deployment.id})...\n`,
    );
  }

  const results = await watchDeployments(ctx, [deployed.deployment.id]);
  const final = results.get(deployed.deployment.id);
  if (final?.status === 'failed') {
    return 1;
  }
  return 0;
}
