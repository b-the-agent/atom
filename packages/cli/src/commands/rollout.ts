import { readFile } from 'node:fs/promises';
import type {
  Rollout,
  RolloutCheckResult,
  RolloutWave,
  WaveSpec,
} from '@atom/sdk';
import { getFlag, getFlags } from '../args.js';
import type { CommandContext } from '../context.js';
import {
  formatOtaStatus,
  formatRelativeTime,
  formatTable,
  type Style,
} from '../format.js';
import { resolveRelease } from '../resolve.js';

const USAGE = `Usage: atom rollout <create|list|status|wait|continue|abort> ...

  atom rollout create <release> [--fleet <f>] --wave '<spec>' [--wave '<spec>' ...] [--file rollout.json|yaml]
  atom rollout list [--status <s>] [--release <release>] [--limit <n>]
  atom rollout status <id>
  atom rollout wait <id> [--timeout 2h]
  atom rollout continue <id> [--note "what you checked"]
  atom rollout abort <id> [--note "why"]

<release> is a release ID, UID, or version.

Wave spec: space-separated key=value pairs, one --wave per wave, in order.
  tag=<tag> | devices=<name|uid>,... | rest    which devices (exactly one)
  checks=<check>,...                            came_back, stayed_up, no_crash_reboots, manual,
                                                or expressions like "error_logs <= baseline",
                                                "failed_spans < 2", "reading:sys.heap_free > 40000",
                                                "call:selftest == 0"
  soak=30m  min_devices=N  max_failures=N  install_timeout=24h  name=<label>
Quote a value or list item with "..." or '...' when it contains spaces or commas.

Examples:
  atom rollout create 1.2.0 \\
    --wave 'devices=bench-1 checks=came_back,manual' \\
    --wave 'tag=desk soak=30m checks=came_back,stayed_up,no_crash_reboots,"error_logs <= baseline",manual' \\
    --wave rest

--file takes {"release_id", "fleet", "waves": [...]} or just the waves array, with
waves shaped like the API's (tag, devices, rest, checks, soak, ...).

\`atom rollout wait\` exits 0 when the rollout is waiting or completed, 3 when halted,
4 when aborted, 2 when --timeout passes while it is still running, and 1 on errors.`;

const LIST_KEYS = new Set(['devices', 'checks']);
const KEY_ALIASES: Record<string, string> = {
  device: 'devices',
  check: 'checks',
  'min-devices': 'min_devices',
  'max-failures': 'max_failures',
  'install-timeout': 'install_timeout',
};
const WAVE_KEYS = [
  'name',
  'tag',
  'devices',
  'rest',
  'checks',
  'soak',
  'min_devices',
  'max_failures',
  'install_timeout',
];

/** Splits s on unquoted characters matching isSep, keeping quotes in the parts. */
function splitUnquoted(s: string, isSep: (c: string) => boolean): string[] {
  const parts: string[] = [];
  let current = '';
  let quote: string | null = null;
  let started = false;
  for (const c of s) {
    if (quote) {
      current += c;
      if (c === quote) quote = null;
    } else if (c === '"' || c === "'") {
      quote = c;
      current += c;
      started = true;
    } else if (isSep(c)) {
      if (started) parts.push(current);
      current = '';
      started = false;
    } else {
      current += c;
      started = true;
    }
  }
  if (quote) {
    throw new Error(`Unclosed ${quote} in wave spec "${s}".`);
  }
  if (started) parts.push(current);
  return parts;
}

function unquote(s: string): string {
  let out = '';
  let quote: string | null = null;
  for (const c of s) {
    if (quote) {
      if (c === quote) quote = null;
      else out += c;
    } else if (c === '"' || c === "'") {
      quote = c;
    } else {
      out += c;
    }
  }
  return out.trim();
}

function parseCount(key: string, raw: string, spec: string): number {
  if (!/^\d+$/.test(raw)) {
    throw new Error(`${key} must be a whole number in wave "${spec}".`);
  }
  return Number(raw);
}

/**
 * Parses one --wave spec such as
 * `tag=desk soak=30m checks=came_back,"error_logs <= baseline",manual`.
 */
export function parseWaveSpec(spec: string): WaveSpec {
  const wave: WaveSpec = {};
  const tokens = splitUnquoted(spec, (c) => /\s/.test(c));
  if (tokens.length === 0) {
    throw new Error('Empty wave spec. Use tag=<tag>, devices=<a,b>, or rest.');
  }

  for (const token of tokens) {
    const eq = token.indexOf('=');
    const rawKey = (eq === -1 ? token : token.slice(0, eq)).toLowerCase();
    const key = KEY_ALIASES[rawKey] ?? rawKey;
    const rawValue = eq === -1 ? undefined : token.slice(eq + 1);

    if (!WAVE_KEYS.includes(key)) {
      throw new Error(
        `Unknown wave key "${rawKey}" in "${spec}". Use: ${WAVE_KEYS.join(', ')}.`,
      );
    }
    if (key === 'rest') {
      if (rawValue !== undefined && !['true', 'false'].includes(unquote(rawValue))) {
        throw new Error(`rest takes no value (or true/false) in wave "${spec}".`);
      }
      wave.rest = rawValue === undefined || unquote(rawValue) === 'true';
      continue;
    }
    if (rawValue === undefined) {
      throw new Error(`Wave key "${key}" needs a value, like ${key}=... in "${spec}".`);
    }

    if (LIST_KEYS.has(key)) {
      const items = splitUnquoted(rawValue, (c) => c === ',')
        .map(unquote)
        .filter((item) => item !== '');
      if (key === 'devices') wave.devices = [...(wave.devices ?? []), ...items];
      else wave.checks = [...(wave.checks ?? []), ...items];
      continue;
    }

    const value = unquote(rawValue);
    switch (key) {
      case 'min_devices':
        wave.min_devices = parseCount(key, value, spec);
        break;
      case 'max_failures':
        wave.max_failures = parseCount(key, value, spec);
        break;
      case 'name':
        wave.name = value;
        break;
      case 'tag':
        wave.tag = value;
        break;
      case 'soak':
        wave.soak = value;
        break;
      case 'install_timeout':
        wave.install_timeout = value;
        break;
    }
  }

  return wave;
}

/** Parses durations like 90, 90s, 30m, 2h, or 1d into milliseconds. */
function parseDurationMs(raw: string): number {
  const m = /^(\d+(?:\.\d+)?)(s|m|h|d)?$/.exec(raw.trim());
  if (!m) {
    throw new Error(`"${raw}" is not a duration such as 90s, 30m, 2h, or 1d.`);
  }
  const unit = { s: 1, m: 60, h: 3600, d: 86400 }[m[2] ?? 's'] ?? 1;
  return Number(m[1]) * unit * 1000;
}

function parseRolloutId(ctx: CommandContext, verb: string, extra = ''): string {
  const id = ctx.args.positionals[2];
  if (!id) {
    throw new Error(`Usage: atom rollout ${verb} <id>${extra}`);
  }
  return id;
}

export async function runRolloutCommand(ctx: CommandContext): Promise<number> {
  const sub = ctx.args.positionals[1];
  switch (sub) {
    case 'create':
      return await runRolloutCreate(ctx);
    case 'list':
    case 'ls':
      return await runRolloutList(ctx);
    case 'status':
    case 'get':
    case 'show':
      return await runRolloutStatus(ctx);
    case 'wait':
      return await runRolloutWait(ctx);
    case 'continue':
      return await runRolloutDecision(ctx, 'continue');
    case 'abort':
      return await runRolloutDecision(ctx, 'abort');
    case undefined:
    case 'help':
      ctx.stdout(`${USAGE}\n`);
      return sub ? 0 : 1;
    default:
      throw new Error(
        `Unknown rollout subcommand "${sub}". Use: create, list, status, wait, continue, abort.`,
      );
  }
}

async function readRolloutFile(
  path: string,
): Promise<{ release_id?: number; fleet?: string; waves: WaveSpec[] }> {
  const text = await readFile(path, 'utf8');
  const parsed: unknown = /\.json$/i.test(path)
    ? JSON.parse(text)
    : Bun.YAML.parse(text);
  if (Array.isArray(parsed)) {
    return { waves: parsed as WaveSpec[] };
  }
  if (parsed && typeof parsed === 'object' && 'waves' in parsed) {
    return parsed as { release_id?: number; fleet?: string; waves: WaveSpec[] };
  }
  throw new Error(`${path} must hold a waves array or an object with "waves".`);
}

async function runRolloutCreate(ctx: CommandContext): Promise<number> {
  const releaseRef = ctx.args.positionals[2];
  const filePath = getFlag(ctx.args, 'file');
  const fromFile = filePath ? await readRolloutFile(filePath) : undefined;
  const waves = [
    ...(fromFile?.waves ?? []),
    ...getFlags(ctx.args, 'wave').map(parseWaveSpec),
  ];
  if ((!releaseRef && fromFile?.release_id === undefined) || waves.length === 0) {
    throw new Error(
      `Usage: atom rollout create <release> [--fleet <f>] --wave '<spec>' ... [--file rollout.yaml]\nRun \`atom rollout help\` for the wave spec syntax.`,
    );
  }

  const client = ctx.requireClient();
  const fleet = getFlag(ctx.args, 'fleet') ?? fromFile?.fleet;
  const releaseId = releaseRef
    ? (await resolveRelease(client, releaseRef, fleet)).id
    : fromFile!.release_id!;

  const rollout = await client.rollouts.create({
    release_id: releaseId,
    ...(fleet ? { fleet } : {}),
    waves,
  });
  if (ctx.json) {
    ctx.printJson({ rollout });
    return 0;
  }
  ctx.stdout(
    `${ctx.style.green('✓')} Started rollout #${rollout.id} of ${ctx.style.bold(rollout.release_version ?? `release #${rollout.release_id}`)} to fleet ${ctx.style.bold(rollout.fleet)}\n\n`,
  );
  ctx.stdout(renderRollout(rollout, ctx.style));
  return 0;
}

async function runRolloutList(ctx: CommandContext): Promise<number> {
  const client = ctx.requireClient();
  const status = getFlag(ctx.args, 'status');
  const releaseRef = getFlag(ctx.args, 'release', 'release-id');
  const limit = getFlag(ctx.args, 'limit');
  const release_id = releaseRef
    ? (await resolveRelease(client, releaseRef)).id
    : undefined;
  const rollouts = await client.rollouts.list({
    ...(status ? { status } : {}),
    ...(release_id !== undefined ? { release_id } : {}),
    ...(limit ? { limit: Number(limit) } : {}),
  });

  if (ctx.json) {
    ctx.printJson({ rollouts });
    return 0;
  }
  const s = ctx.style;
  if (rollouts.length === 0) {
    ctx.stdout(`${s.dim('No rollouts found.')}\n`);
    return 0;
  }
  ctx.stdout(
    formatTable(
      ['ID', 'STATUS', 'RELEASE', 'FLEET', 'WAVE', 'CREATED'],
      rollouts.map((r) => {
        const waves = r.waves ?? [];
        const wave = waves[r.current_wave];
        return [
          String(r.id),
          formatRolloutStatus(r.status, s),
          s.cyan(r.release_version ?? `#${r.release_id}`),
          r.fleet,
          wave
            ? `${r.current_wave + 1}/${waves.length} ${wave.name} ${s.dim(`(${wave.status})`)}`
            : s.dim(`${waves.length}/${waves.length}`),
          formatRelativeTime(r.created_at),
        ];
      }),
      s,
    ) + '\n',
  );
  return 0;
}

async function runRolloutStatus(ctx: CommandContext): Promise<number> {
  const id = parseRolloutId(ctx, 'status');
  const rollout = await ctx.requireClient().rollouts.get(id);
  if (ctx.json) {
    ctx.printJson({ rollout });
    return 0;
  }
  ctx.stdout(renderRollout(rollout, ctx.style));
  return 0;
}

const SERVER_WAIT_SECONDS = 25;

async function runRolloutWait(ctx: CommandContext): Promise<number> {
  const id = parseRolloutId(ctx, 'wait', ' [--timeout 2h]');
  const timeoutRaw = getFlag(ctx.args, 'timeout');
  const deadline = timeoutRaw ? Date.now() + parseDurationMs(timeoutRaw) : Infinity;
  const client = ctx.requireClient();
  const s = ctx.style;

  let rollout = await client.rollouts.get(id);
  let lastProgress = '';
  while (rollout.status === 'running') {
    const progress = describeProgress(rollout);
    if (!ctx.json && progress !== lastProgress) {
      ctx.stderr(`${s.dim(new Date().toLocaleTimeString())} ${progress}\n`);
      lastProgress = progress;
    }
    const remaining = Math.ceil((deadline - Date.now()) / 1000);
    if (remaining <= 0) break;
    rollout = await client.rollouts.get(id, {
      wait: Math.min(SERVER_WAIT_SECONDS, remaining),
    });
  }

  if (ctx.json) {
    ctx.printJson({ rollout });
  } else {
    ctx.stdout(renderRollout(rollout, s));
  }
  switch (rollout.status) {
    case 'waiting':
    case 'completed':
      return 0;
    case 'halted':
      return 3;
    case 'aborted':
      return 4;
    default:
      if (!ctx.json) {
        ctx.stderr(`${s.yellow('!')} Timed out after ${timeoutRaw}; rollout #${rollout.id} is still ${rollout.status}.\n`);
      }
      return 2;
  }
}

async function runRolloutDecision(
  ctx: CommandContext,
  verb: 'continue' | 'abort',
): Promise<number> {
  const id = parseRolloutId(ctx, verb, ' [--note "..."]');
  const note = getFlag(ctx.args, 'note');
  const client = ctx.requireClient();
  const rollout =
    verb === 'continue'
      ? await client.rollouts.continue(id, note)
      : await client.rollouts.abort(id, note);
  if (ctx.json) {
    ctx.printJson({ rollout });
    return 0;
  }
  const s = ctx.style;
  ctx.stdout(
    `${s.green('✓')} ${verb === 'continue' ? 'Continued' : 'Aborted'} rollout #${rollout.id}; it is now ${formatRolloutStatus(rollout.status, s)}\n\n`,
  );
  ctx.stdout(renderRollout(rollout, s));
  return 0;
}

function formatRolloutStatus(status: string, s: Style): string {
  switch (status) {
    case 'running':
      return s.cyan(`↻ ${status}`);
    case 'waiting':
      return s.yellow(`⏸ ${status}`);
    case 'halted':
      return s.red(`✗ ${status}`);
    case 'completed':
      return s.green(`✓ ${status}`);
    case 'aborted':
      return s.red(`■ ${status}`);
    default:
      return s.dim(`· ${status}`);
  }
}

function formatWaveStatus(status: string, s: Style): string {
  switch (status) {
    case 'installing':
    case 'soaking':
      return s.cyan(`↻ ${status}`);
    case 'waiting':
      return s.yellow(`⏸ ${status}`);
    case 'passed':
      return s.green(`✓ ${status}`);
    case 'failed':
      return s.red(`✗ ${status}`);
    default:
      return s.dim(`· ${status}`);
  }
}

function formatCheckResult(r: RolloutCheckResult, s: Style): string {
  const mark =
    r.status === 'passed'
      ? s.green('✓')
      : r.status === 'failed'
        ? s.red('✗')
        : s.yellow('…');
  const where = r.device ? ` ${s.dim(`on ${r.device}`)}` : '';
  const detail = r.detail ? `  ${r.status === 'failed' ? s.red(r.detail) : s.dim(r.detail)}` : '';
  return `${mark} ${r.check}${where}${detail}`;
}

function pendingCheck(wave: RolloutWave): RolloutCheckResult | undefined {
  return wave.results.find((r) => r.status === 'pending');
}

/** One line saying what a rollout is doing or waiting on. */
function describeProgress(rollout: Rollout): string {
  const wave = rollout.waves?.[rollout.current_wave];
  if (!wave) return rollout.status;
  const label = `wave ${rollout.current_wave + 1} (${wave.name}) ${wave.status}`;
  const pending = pendingCheck(wave);
  return pending ? `${label}: ${pending.check} ${pending.detail ?? ''}`.trim() : label;
}

function formatDurationSeconds(seconds: number): string {
  if (seconds <= 0) return '0';
  if (seconds % 86400 === 0) return `${seconds / 86400}d`;
  if (seconds % 3600 === 0) return `${seconds / 3600}h`;
  if (seconds % 60 === 0) return `${seconds / 60}m`;
  return `${seconds}s`;
}

/** A readable view of a rollout, its waves, members, and check results. */
export function renderRollout(rollout: Rollout, s: Style): string {
  const lines: string[] = [];
  const waves = rollout.waves ?? [];
  const current = waves[rollout.current_wave];
  const n = rollout.current_wave + 1;

  lines.push(
    `${s.bold(`Rollout #${rollout.id}`)} ${s.dim(rollout.uid)}  ${formatRolloutStatus(rollout.status, s)}`,
  );
  lines.push(
    `  Release ${s.cyan(rollout.release_version ?? '?')} ${s.dim(`(#${rollout.release_id})`)} → fleet ${s.bold(rollout.fleet)}  ${s.dim(`created ${formatRelativeTime(rollout.created_at)}${rollout.created_by ? ` by ${rollout.created_by}` : ''}`)}`,
  );

  switch (rollout.status) {
    case 'waiting':
      lines.push(
        `  ${s.yellow('▶ Waiting on you:')} wave ${n} (${current?.name ?? '?'}) passed its checks and waits for a manual continue.`,
      );
      lines.push(
        `    ${s.dim(`atom rollout continue ${rollout.id} --note "what you checked"`)}  or  ${s.dim(`atom rollout abort ${rollout.id}`)}`,
      );
      break;
    case 'halted':
      lines.push(`  ${s.red('▶ Halted:')} ${rollout.halted_reason}`);
      lines.push(
        `    ${s.dim(`atom rollout continue ${rollout.id} --note "..."`)} overrides the failure; ${s.dim(`atom rollout abort ${rollout.id}`)} stops it.`,
      );
      break;
    case 'running':
      if (current) {
        lines.push(`  ${s.cyan('▶ Running:')} ${describeProgress(rollout)}`);
        const staged = (current.members ?? []).filter(
          (m) => m.status === 'staged' && m.deployment_id,
        );
        for (const m of staged) {
          lines.push(
            `    ${s.yellow('!')} ${m.name} staged the update and waits for its update policy${m.error ? ` (${m.error})` : ''}; install now with ${s.dim(`atom ota apply ${m.deployment_id}`)}`,
          );
        }
      }
      break;
    case 'aborted':
      if (rollout.halted_reason) lines.push(`  ${s.red('▶')} ${rollout.halted_reason}`);
      break;
  }

  waves.forEach((wave, i) => {
    lines.push('');
    const marker = i === rollout.current_wave && rollout.status !== 'completed' ? s.bold('→') : ' ';
    const extras: string[] = [];
    if (wave.soak_seconds > 0) extras.push(`soak ${formatDurationSeconds(wave.soak_seconds)}`);
    if (wave.min_devices > 0) extras.push(`min ${wave.min_devices}`);
    if (wave.max_failures > 0) extras.push(`max failures ${wave.max_failures}`);
    lines.push(
      `${marker} ${s.bold(`Wave ${i + 1}`)}  ${wave.name}  ${formatWaveStatus(wave.status, s)}${extras.length ? `  ${s.dim(extras.join(', '))}` : ''}`,
    );
    lines.push(
      `    Checks: ${wave.checks.length > 0 ? wave.checks.join(', ') : s.dim('none')}`,
    );

    const members = wave.members ?? [];
    if (members.length > 0) {
      const table = formatTable(
        ['DEVICE', 'ONLINE', 'FW', 'UPDATE', 'DEPLOY', 'UPDATED', 'ERROR'],
        members.map((m) => [
          s.bold(m.name),
          m.online ? s.green('●') : s.dim('○'),
          m.firmware_version || s.dim('—'),
          formatOtaStatus(m.status, s),
          m.deployment_id ? `#${m.deployment_id}` : s.dim('—'),
          formatRelativeTime(m.updated_at),
          m.error ? (m.status === 'failed' ? s.red(m.error) : s.dim(m.error)) : '',
        ]),
        s,
      );
      lines.push(...table.split('\n').map((l) => `    ${l}`));
    } else if (wave.status !== 'pending') {
      lines.push(`    ${s.dim('No devices matched this wave.')}`);
    }

    for (const r of wave.results) {
      lines.push(`    ${formatCheckResult(r, s)}`);
    }
    if (wave.continued_by) {
      lines.push(
        `    ${s.dim(`Continued by ${wave.continued_by}`)}${wave.note ? `: ${wave.note}` : ''}`,
      );
    }
  });

  return `${lines.join('\n')}\n`;
}
