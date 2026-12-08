import type {
  DeviceEvent,
  FirmwareRelease,
  TokenScope,
} from '@atom/sdk';
import { getFlag, hasFlag } from '../args.js';
import type { CommandContext } from '../context.js';
import {
  formatBytes,
  formatRelativeTime,
  formatTable,
} from '../format.js';
import { parseTypedValue, resolveDevice } from '../resolve.js';

export async function runStatusCommand(ctx: CommandContext): Promise<number> {
  const fetchFn = ctx.fetchImpl ?? globalThis.fetch;
  let versionInfo: Record<string, unknown> | null = null;
  let reachable = false;
  let versionError: string | undefined;

  try {
    const res = await fetchFn(`${ctx.config.url}/api/version`, {
      headers: { Accept: 'application/json' },
    });
    if (res.ok) {
      reachable = true;
      versionInfo = (await res.json()) as Record<string, unknown>;
    } else {
      versionError = `HTTP ${res.status}`;
    }
  } catch (err) {
    versionError = err instanceof Error ? err.message : String(err);
  }

  let devicesTotal = 0;
  let devicesOnline = 0;
  let devicesOffline = 0;
  let fleets: Record<string, { total: number; online: number }> = {};
  let recentReleases: FirmwareRelease[] = [];
  let authWarning: string | undefined;

  if (reachable && ctx.config.token) {
    const client = ctx.requireClient();
    try {
      const devices = await client.devices.list();
      devicesTotal = devices.length;
      for (const d of devices) {
        if (d.online) devicesOnline += 1;
        else devicesOffline += 1;
        const f = fleets[d.fleet] ?? { total: 0, online: 0 };
        f.total += 1;
        if (d.online) f.online += 1;
        fleets[d.fleet] = f;
      }
    } catch (err) {
      authWarning = err instanceof Error ? err.message : String(err);
    }
    try {
      const rels = await client.releases.list();
      recentReleases = rels.slice(0, 5);
    } catch {
      // Server may not have releases enabled or token lacks scope
    }
  } else if (reachable && !ctx.config.token) {
    authWarning = 'No token configured — run `atom login` to see fleet stats.';
  }

  if (ctx.json) {
    ctx.printJson({
      url: ctx.config.url,
      reachable,
      version: versionInfo,
      ...(versionError ? { error: versionError } : {}),
      ...(authWarning ? { warning: authWarning } : {}),
      devices: {
        total: devicesTotal,
        online: devicesOnline,
        offline: devicesOffline,
      },
      fleets,
      recent_releases: recentReleases,
    });
    return reachable ? 0 : 1;
  }

  const s = ctx.style;
  ctx.stdout(`${s.bold(s.cyan('Atom Status'))}\n`);
  ctx.stdout(
    `  Server:  ${ctx.config.url} ${reachable ? s.green('● reachable') : s.red(`○ unreachable (${versionError ?? 'error'})`)}\n`,
  );
  if (versionInfo) {
    const verStr = Object.entries(versionInfo)
      .map(([k, v]) => `${k}=${String(v)}`)
      .join(' ');
    ctx.stdout(`  Version: ${s.dim(verStr)}\n`);
  }
  if (authWarning) {
    ctx.stdout(`  ${s.yellow('!')} ${authWarning}\n`);
  } else if (reachable) {
    ctx.stdout(
      `  Devices: ${s.bold(String(devicesTotal))} total (${s.green(`${devicesOnline} online`)}, ${s.dim(`${devicesOffline} offline`)})\n`,
    );
    const fleetNames = Object.keys(fleets);
    if (fleetNames.length > 0) {
      const fleetSummary = fleetNames
        .map((f) => `${f} (${fleets[f]!.online}/${fleets[f]!.total})`)
        .join(', ');
      ctx.stdout(`  Fleets:  ${fleetSummary}\n`);
    }
    if (recentReleases.length > 0) {
      ctx.stdout(`\n${s.bold('Recent Releases')}\n`);
      ctx.stdout(
        formatTable(
          ['ID', 'VERSION', 'PLATFORM', 'FLEET', 'SIZE', 'CREATED'],
          recentReleases.map((r) => [
            String(r.id),
            s.cyan(r.version),
            r.platform,
            r.fleet,
            formatBytes(r.size_bytes),
            formatRelativeTime(r.created_at),
          ]),
          s,
        ) + '\n',
      );
    }
  }

  return reachable ? 0 : 1;
}

export async function runTokensCommand(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const sub = ctx.args.positionals[1] ?? 'list';
  const s = ctx.style;

  if (sub === 'list') {
    const tokens = await client.tokens.list();
    if (ctx.json) {
      ctx.printJson({ tokens });
      return 0;
    }
    if (tokens.length === 0) {
      ctx.stdout(`${s.dim('No API tokens found.')}\n`);
      return 0;
    }
    ctx.stdout(
      formatTable(
        ['ID', 'NAME', 'SCOPE', 'DEVICE', 'LAST USED'],
        tokens.map((t) => [
          String(t.id),
          s.bold(t.name),
          t.scope === 'admin'
            ? s.magenta(t.scope)
            : t.scope === 'fleet' || t.scope === 'provision'
              ? s.cyan(t.fleet_id != null ? `${t.scope} (fleet ${t.fleet_id})` : t.scope)
              : s.green(t.scope),
          t.device_id != null ? String(t.device_id) : s.dim('—'),
          formatRelativeTime(t.last_used_at),
        ]),
        s,
      ) + '\n',
    );
    return 0;
  }

  if (sub === 'create') {
    const name = ctx.args.positionals[2] ?? getFlag(ctx.args, 'name');
    if (!name) {
      throw new Error(
        'Usage: atom tokens create <name> [--scope admin|fleet|device|provision] [--device <id>] [--fleet <name>]',
      );
    }
    const scope = (getFlag(ctx.args, 'scope') ?? 'admin') as TokenScope;
    const deviceRef = getFlag(ctx.args, 'device', 'device-id');
    let deviceId: number | undefined;
    if (deviceRef) {
      const dev = await resolveDevice(client, deviceRef);
      deviceId = dev.id;
    }

    const fleetName = getFlag(ctx.args, 'fleet');
    const fleetId = fleetName !== undefined ? (await client.fleets.get(fleetName)).id : undefined;

    const res = await client.tokens.create({
      name,
      scope,
      ...(deviceId !== undefined ? { device_id: deviceId } : {}),
      ...(fleetId !== undefined ? { fleet_id: fleetId } : {}),
    });
    if (ctx.json) {
      ctx.printJson(res);
      return 0;
    }
    ctx.stdout(
      `${s.green('✓')} Created token ${s.bold(res.token.name)} (id=${res.token.id}, scope=${res.token.scope})\n`,
    );
    ctx.stdout(`  Plaintext: ${s.yellow(res.plaintext)}\n`);
    ctx.stdout(
      `  ${s.dim('Save this token now — it will not be shown again.')}\n`,
    );
    return 0;
  }

  if (sub === 'delete' || sub === 'rm') {
    const id = ctx.args.positionals[2];
    if (!id) {
      throw new Error('Usage: atom tokens delete <id>');
    }
    await client.tokens.delete(id);
    if (ctx.json) {
      ctx.printJson({ deleted: true, id: Number(id) || id });
    } else {
      ctx.stdout(`${s.green('✓')} Deleted token ${id}\n`);
    }
    return 0;
  }

  throw new Error(`Unknown tokens subcommand "${sub}". Use: list, create, delete.`);
}

export async function runDevicesCommand(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const sub = ctx.args.positionals[1] ?? 'list';
  const s = ctx.style;

  if (sub === 'list' || sub === 'ls') {
    const tagFilter = getFlag(ctx.args, 'tag');
    let devices = await client.devices.list(
      tagFilter ? { tag: tagFilter } : undefined,
    );
    const fleetFilter = getFlag(ctx.args, 'fleet');
    const platformFilter = getFlag(ctx.args, 'platform');
    if (fleetFilter) {
      devices = devices.filter((d) => d.fleet === fleetFilter);
    }
    if (platformFilter) {
      devices = devices.filter((d) => d.platform === platformFilter);
    }

    if (ctx.json) {
      ctx.printJson({ devices });
      return 0;
    }
    if (devices.length === 0) {
      ctx.stdout(`${s.dim('No devices found.')}\n`);
      return 0;
    }
    ctx.stdout(
      formatTable(
        ['ID', 'STATUS', 'NAME', 'UID', 'FLEET', 'TAGS', 'PLATFORM', 'FW', 'LAST SEEN'],
        devices.map((d) => [
          String(d.id),
          d.online ? s.green('● online') : s.dim('○ offline'),
          s.bold(d.name),
          s.dim(d.uid),
          d.fleet,
          d.tags?.length ? s.cyan(d.tags.join(', ')) : s.dim('—'),
          d.platform || s.dim('—'),
          d.firmware_version || s.dim('—'),
          formatRelativeTime(d.last_seen_at),
        ]),
        s,
      ) + '\n',
    );
    return 0;
  }

  if (sub === 'get' || sub === 'show') {
    const ref = ctx.args.positionals[2];
    if (!ref) {
      throw new Error('Usage: atom devices get <id|uid|name>');
    }
    const dev = await resolveDevice(client, ref);
    if (ctx.json) {
      ctx.printJson({ device: dev });
      return 0;
    }
    ctx.stdout(
      `${s.bold(dev.name)} ${dev.online ? s.green('● online') : s.dim('○ offline')}\n`,
    );
    ctx.stdout(`  ID:        ${dev.id}\n`);
    ctx.stdout(`  UID:       ${dev.uid}\n`);
    ctx.stdout(`  Fleet:     ${dev.fleet}\n`);
    ctx.stdout(
      `  Tags:      ${dev.tags?.length ? dev.tags.join(', ') : s.dim('none')}\n`,
    );
    ctx.stdout(`  Platform:  ${dev.platform || '—'}\n`);
    ctx.stdout(`  Firmware:  ${dev.firmware_version || '—'}\n`);
    ctx.stdout(`  Last Seen: ${formatRelativeTime(dev.last_seen_at)}\n`);
    ctx.stdout(
      `  Functions: ${dev.functions.length > 0 ? dev.functions.join(', ') : s.dim('none')}\n`,
    );
    const varKeys = Object.keys(dev.variables ?? {});
    ctx.stdout(
      `  Variables: ${varKeys.length > 0 ? JSON.stringify(dev.variables) : s.dim('none')}\n`,
    );
    return 0;
  }

  if (sub === 'create') {
    const name = ctx.args.positionals[2] ?? getFlag(ctx.args, 'name');
    if (!name) {
      throw new Error(
        'Usage: atom devices create <name> [--fleet <f>] [--platform <p>] [--firmware <v>]',
      );
    }
    const fleet = getFlag(ctx.args, 'fleet');
    const platform = getFlag(ctx.args, 'platform');
    const firmware_version = getFlag(ctx.args, 'firmware', 'firmware-version');
    const metadataRaw = getFlag(ctx.args, 'metadata');
    let metadata: Record<string, unknown> | undefined;
    if (metadataRaw) {
      metadata = JSON.parse(metadataRaw) as Record<string, unknown>;
    }

    const res = await client.devices.create({
      name,
      ...(fleet ? { fleet } : {}),
      ...(platform ? { platform } : {}),
      ...(firmware_version ? { firmware_version } : {}),
      ...(metadata ? { metadata } : {}),
    });
    if (ctx.json) {
      ctx.printJson(res);
      return 0;
    }
    ctx.stdout(
      `${s.green('✓')} Created device ${s.bold(res.device.name)} (id=${res.device.id}, uid=${res.device.uid})\n`,
    );
    ctx.stdout(`  Device Token: ${s.yellow(res.token)}\n`);
    return 0;
  }

  if (sub === 'update') {
    const ref = ctx.args.positionals[2];
    if (!ref) {
      throw new Error(
        'Usage: atom devices update <id|uid|name> [--name <n>] [--fleet <f>] [--platform <p>] [--firmware <v>]',
      );
    }
    const dev = await resolveDevice(client, ref);
    const name = getFlag(ctx.args, 'name');
    const fleet = getFlag(ctx.args, 'fleet');
    const platform = getFlag(ctx.args, 'platform');
    const firmware_version = getFlag(ctx.args, 'firmware', 'firmware-version');
    const metadataRaw = getFlag(ctx.args, 'metadata');
    const patch: Record<string, unknown> = {};
    if (name !== undefined) patch.name = name;
    if (fleet !== undefined) patch.fleet = fleet;
    if (platform !== undefined) patch.platform = platform;
    if (firmware_version !== undefined) patch.firmware_version = firmware_version;
    if (metadataRaw !== undefined) {
      patch.metadata = JSON.parse(metadataRaw) as Record<string, unknown>;
    }
    if (Object.keys(patch).length === 0) {
      throw new Error(
        'Specify at least one field to update: --name, --fleet, --platform, --firmware, --metadata.',
      );
    }
    const updated = await client.devices.update(dev.id, patch);
    if (ctx.json) {
      ctx.printJson({ device: updated });
      return 0;
    }
    ctx.stdout(
      `${s.green('✓')} Updated device ${s.bold(updated.name)} (id=${updated.id})\n`,
    );
    return 0;
  }

  if (sub === 'delete' || sub === 'rm') {
    const ref = ctx.args.positionals[2];
    if (!ref) {
      throw new Error('Usage: atom devices delete <id|uid|name>');
    }
    const dev = await resolveDevice(client, ref);
    await client.devices.delete(dev.id);
    if (ctx.json) {
      ctx.printJson({ deleted: true, id: dev.id, name: dev.name });
    } else {
      ctx.stdout(
        `${s.green('✓')} Deleted device ${s.bold(dev.name)} (id=${dev.id})\n`,
      );
    }
    return 0;
  }

  if (sub === 'tag' || sub === 'untag') {
    const ref = ctx.args.positionals[2];
    const tags = ctx.args.positionals.slice(3).map((t) => t.trim()).filter(Boolean);
    if (!ref || tags.length === 0) {
      throw new Error(`Usage: atom devices ${sub} <id|uid|name> <tag...>`);
    }
    const dev = await resolveDevice(client, ref);
    const current = dev.tags ?? [];
    const next =
      sub === 'tag'
        ? [...current, ...tags.filter((t) => !current.includes(t))]
        : current.filter((t) => !tags.includes(t));
    const updated = await client.devices.update(dev.id, { tags: next });
    if (ctx.json) {
      ctx.printJson({ device: updated });
      return 0;
    }
    const shown = updated.tags ?? next;
    ctx.stdout(
      `${s.green('✓')} ${s.bold(updated.name)} tags: ${shown.length > 0 ? s.cyan(shown.join(', ')) : s.dim('none')}\n`,
    );
    return 0;
  }

  throw new Error(
    `Unknown devices subcommand "${sub}". Use: list, get, create, update, delete, tag, untag.`,
  );
}

export async function runVarsCommand(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const sub = ctx.args.positionals[1];
  const s = ctx.style;

  if (sub === 'get') {
    const ref = ctx.args.positionals[2];
    const key = ctx.args.positionals[3];
    if (!ref) {
      throw new Error('Usage: atom vars get <device> [key]');
    }
    if (key !== undefined) {
      return await printLiveVariable(ctx, ref, key);
    }
    const dev = await resolveDevice(client, ref);
    const vars = await client.variables.getAll(dev.id);

    if (ctx.json) {
      ctx.printJson({ device_id: dev.id, variables: vars });
      return 0;
    }
    const entries = Object.entries(vars);
    if (entries.length === 0) {
      ctx.stdout(`${s.dim(`No variables on ${dev.name}.`)}\n`);
      return 0;
    }
    ctx.stdout(
      formatTable(
        ['KEY', 'VALUE', 'TYPE'],
        entries.map(([k, v]) => [
          s.bold(k),
          typeof v === 'string' ? v : JSON.stringify(v),
          s.dim(v === null ? 'null' : typeof v),
        ]),
        s,
      ) + '\n',
    );
    return 0;
  }

  if (sub === 'set') {
    const ref = ctx.args.positionals[2];
    const key = ctx.args.positionals[3];
    const rawValue = ctx.args.positionals[4];
    if (!ref || !key || rawValue === undefined) {
      throw new Error('Usage: atom vars set <device> <key> <value>');
    }
    const dev = await resolveDevice(client, ref);
    const value = parseTypedValue(rawValue);
    const res = await client.variables.set(dev.id, key, value);
    if (ctx.json) {
      ctx.printJson({ device_id: dev.id, ...res });
      return 0;
    }
    ctx.stdout(
      `${s.green('✓')} ${s.bold(dev.name)}.${s.cyan(res.key)} = ${JSON.stringify(res.value)}\n`,
    );
    return 0;
  }

  throw new Error('Usage: atom vars get <device> [key] | vars set <device> <key> <value>');
}

export async function runGetCommand(ctx: CommandContext): Promise<number> {
  const ref = ctx.args.positionals[1];
  const key = ctx.args.positionals[2];
  if (!ref || !key) {
    throw new Error('Usage: atom get <device> <variable>');
  }
  return await printLiveVariable(ctx, ref, key);
}

async function printLiveVariable(
  ctx: CommandContext,
  ref: string,
  key: string,
): Promise<number> {
  const client = ctx.requireClient();
  const dev = await resolveDevice(client, ref);
  const res = await client.variables.get(dev.id, key);
  if (ctx.json) {
    ctx.printJson({ device_id: dev.id, ...res });
    return 0;
  }
  const value =
    typeof res.value === 'string' ? res.value : JSON.stringify(res.value ?? null);
  ctx.stdout(`${value}\n`);
  if (res.cached) {
    ctx.stderr(
      `${ctx.style.dim(`(stored value; ${dev.name} did not answer a live read)`)}\n`,
    );
  }
  return 0;
}

export async function runCallCommand(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const ref = ctx.args.positionals[1];
  const fnName = ctx.args.positionals[2];
  const arg = ctx.args.positionals[3] ?? '';
  if (!ref || !fnName) {
    throw new Error('Usage: atom call <device> <fn> [arg] [--timeout <ms>]');
  }

  const timeoutStr = getFlag(ctx.args, 'timeout');
  const timeout_ms = timeoutStr ? Number(timeoutStr) : undefined;
  const dev = await resolveDevice(client, ref);

  const start = performance.now();
  const result = await client.functions.call(
    dev.id,
    fnName,
    arg,
    timeout_ms ? { timeout_ms } : undefined,
  );
  const latencyMs = Math.round(performance.now() - start);

  if (ctx.json) {
    ctx.printJson({ ...result, latency_ms: latencyMs });
    return result.error ? 1 : 0;
  }

  const s = ctx.style;
  if (result.error) {
    ctx.stdout(
      `${s.red('✗')} ${s.bold(dev.name)}.${fnName}(${JSON.stringify(arg)}) failed ${s.dim(`(${latencyMs}ms)`)}\n`,
    );
    ctx.stdout(`  Error: ${s.red(result.error)}\n`);
    return 1;
  }

  ctx.stdout(
    `${s.green('✓')} ${s.bold(dev.name)}.${fnName}(${JSON.stringify(arg)}) => ${s.cyan(JSON.stringify(result.return_value))} ${s.dim(`(${latencyMs}ms)`)}\n`,
  );
  return 0;
}

export async function runPubCommand(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const name = ctx.args.positionals[1];
  const data = ctx.args.positionals[2] ?? '';
  if (!name) {
    throw new Error(
      'Usage: atom pub <name> [data] [--fleet <f>] [--private] [--ttl <s>] [--content-type <type>]',
    );
  }
  const fleet = getFlag(ctx.args, 'fleet');
  const isPrivate = hasFlag(ctx.args, 'private');
  const ttlStr = getFlag(ctx.args, 'ttl');
  const ttl = ttlStr ? Number(ttlStr) : undefined;
  const contentType = getFlag(ctx.args, 'content-type');

  const event = await client.publish(name, data, {
    ...(fleet ? { fleet } : {}),
    ...(isPrivate ? { private: true } : {}),
    ...(ttl !== undefined ? { ttl } : {}),
    ...(contentType ? { contentType } : {}),
  });

  if (ctx.json) {
    ctx.printJson({ event });
    return 0;
  }

  const s = ctx.style;
  ctx.stdout(
    `${s.green('✓')} Published ${s.bold(event.name)} ${s.dim(`(id=${event.id}, fleet=${event.fleet})`)} ${event.data}\n`,
  );
  return 0;
}

export async function runSubCommand(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const prefix = ctx.args.positionals[1] ?? getFlag(ctx.args, 'prefix') ?? '';
  const fleet = getFlag(ctx.args, 'fleet');
  const useSSE = hasFlag(ctx.args, 'sse');
  const s = ctx.style;

  const formatEvent = (ev: DeviceEvent): void => {
    if (ctx.json) {
      ctx.stdout(`${JSON.stringify(ev)}\n`);
      return;
    }
    const ts = ev.published_at
      ? new Date(ev.published_at).toLocaleTimeString()
      : new Date().toLocaleTimeString();
    const src = ev.source_name || 'server';
    ctx.stdout(
      `${s.dim(ts)} ${s.cyan(ev.name)} ${s.dim(`[${ev.fleet}/${src}]`)} ${ev.data}\n`,
    );
  };

  if (!ctx.json) {
    ctx.stderr(
      `${s.dim(`Subscribed (${useSSE ? 'SSE' : 'WS'}) to "${prefix || '*'}"${fleet ? ` in fleet "${fleet}"` : ''} — press Ctrl+C to stop`)}\n`,
    );
  }

  const controller = new AbortController();
  const onSigInt = (): void => controller.abort();
  const onExternalAbort = (): void => controller.abort();

  if (ctx.signal) {
    if (ctx.signal.aborted) {
      controller.abort();
    } else {
      ctx.signal.addEventListener('abort', onExternalAbort, { once: true });
    }
  }
  process.once('SIGINT', onSigInt);

  try {
    if (useSSE) {
      const stream = client.streamSSE(prefix, formatEvent, {
        ...(fleet ? { fleet } : {}),
        signal: controller.signal,
      });
      await stream.done;
    } else {
      const unsub = client.subscribe(prefix, formatEvent, {
        ...(fleet ? { fleet } : {}),
        signal: controller.signal,
      });
      await new Promise<void>((resolve) => {
        if (controller.signal.aborted) {
          resolve();
          return;
        }
        controller.signal.addEventListener('abort', () => resolve(), {
          once: true,
        });
      });
      unsub();
      client.disconnect();
    }
  } finally {
    process.off('SIGINT', onSigInt);
    ctx.signal?.removeEventListener('abort', onExternalAbort);
  }

  return 0;
}
