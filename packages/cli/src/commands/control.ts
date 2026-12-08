import type { DeviceCommand, DeviceCommandRecord, DeviceVitalsRecord } from '@diy-deviceos/sdk';
import { getFlag, hasFlag } from '../args.js';
import type { CommandContext } from '../context.js';
import { formatBytes, formatRelativeTime, formatTable } from '../format.js';
import { resolveDevice } from '../resolve.js';

const DEVICE_COMMANDS: DeviceCommand[] = [
  'reset',
  'safe_mode',
  'factory_reset',
  'setup',
  'vitals',
];

export async function runSignalCommand(ctx: CommandContext): Promise<number> {
  const ref = ctx.args.positionals[1];
  const state = ctx.args.positionals[2] ?? 'on';
  if (!ref || (state !== 'on' && state !== 'off')) {
    throw new Error('Usage: atom signal <device> [on|off]');
  }
  const client = ctx.requireClient();
  const dev = await resolveDevice(client, ref);
  const on = state === 'on';
  await client.devices.signal(dev.id, on);

  if (ctx.json) {
    ctx.printJson({ device_id: dev.id, signal: on });
    return 0;
  }
  const s = ctx.style;
  ctx.stdout(
    `${s.green('✓')} ${on ? 'Started' : 'Stopped'} identify signal on ${s.bold(dev.name)}\n`,
  );
  return 0;
}

export async function runResetCommand(ctx: CommandContext): Promise<number> {
  const ref = ctx.args.positionals[1];
  if (!ref) {
    throw new Error('Usage: atom reset <device> [--safe-mode|--factory]');
  }
  const command: DeviceCommand = hasFlag(ctx.args, 'factory')
    ? 'factory_reset'
    : hasFlag(ctx.args, 'safe-mode')
      ? 'safe_mode'
      : 'reset';
  return await sendCommand(ctx, ref, command);
}

export async function runDeviceCommand(ctx: CommandContext): Promise<number> {
  const ref = ctx.args.positionals[1];
  const command = ctx.args.positionals[2] as DeviceCommand | undefined;
  if (ref && !command) {
    return await listCommands(ctx, ref);
  }
  if (!ref || !command || !DEVICE_COMMANDS.includes(command)) {
    throw new Error(
      `Usage: atom command <device> <${DEVICE_COMMANDS.join('|')}>`,
    );
  }
  return await sendCommand(ctx, ref, command);
}

async function sendCommand(
  ctx: CommandContext,
  ref: string,
  command: DeviceCommand,
): Promise<number> {
  const client = ctx.requireClient();
  const dev = await resolveDevice(client, ref);
  const res = await client.devices.command(dev.id, command);
  const answer =
    hasFlag(ctx.args, 'wait') && res.command_id
      ? await waitForAnswer(client, dev.id, res.command_id)
      : undefined;

  if (ctx.json) {
    ctx.printJson({ device_id: dev.id, ...res, ...(answer ? { status: answer.status, error: answer.error } : {}) });
    return answer && (answer.status === 'failed' || answer.status === 'unsupported') ? 1 : 0;
  }
  const s = ctx.style;
  ctx.stdout(
    `${s.green('✓')} Sent ${s.cyan(command)} to ${s.bold(dev.name)}${res.command_id ? ` ${s.dim(`(command_id=${res.command_id})`)}` : ''}\n`,
  );
  if (hasFlag(ctx.args, 'wait')) {
    if (!answer) {
      ctx.stdout(`${s.yellow('○')} No answer from the device yet\n`);
      return 0;
    }
    ctx.stdout(`${formatCommandStatus(ctx, answer)}\n`);
    return answer.status === 'failed' || answer.status === 'unsupported' ? 1 : 0;
  }
  return 0;
}

// The device answers within a round trip; 5 s covers a slow link.
async function waitForAnswer(
  client: ReturnType<CommandContext['requireClient']>,
  deviceId: number,
  commandId: string,
): Promise<DeviceCommandRecord | undefined> {
  const deadline = Date.now() + 5000;
  while (Date.now() < deadline) {
    const found = (await client.devices.commands(deviceId)).find(
      (c) => c.command_id === commandId,
    );
    if (found && found.status !== 'sent') {
      return found;
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  return undefined;
}

function formatCommandStatus(ctx: CommandContext, c: DeviceCommandRecord): string {
  const s = ctx.style;
  const color =
    c.status === 'done'
      ? s.green
      : c.status === 'deferred' || c.status === 'sent'
        ? s.yellow
        : s.red;
  return `${color(c.status)}${c.error ? ` ${s.dim(c.error)}` : ''}`;
}

async function listCommands(ctx: CommandContext, ref: string): Promise<number> {
  const client = ctx.requireClient();
  const dev = await resolveDevice(client, ref);
  const commands = await client.devices.commands(dev.id);
  if (ctx.json) {
    ctx.printJson({ device_id: dev.id, commands });
    return 0;
  }
  if (commands.length === 0) {
    ctx.stdout(`No commands sent to ${dev.name} yet\n`);
    return 0;
  }
  for (const c of commands) {
    ctx.stdout(
      `${ctx.style.dim(c.created_at)}  ${ctx.style.cyan(c.command.padEnd(13))} ${formatCommandStatus(ctx, c)}\n`,
    );
  }
  return 0;
}

export async function runVitalsCommand(ctx: CommandContext): Promise<number> {
  const ref = ctx.args.positionals[1];
  if (!ref) {
    throw new Error('Usage: atom vitals <device> [--refresh] [--limit <n>]');
  }
  const client = ctx.requireClient();
  const dev = await resolveDevice(client, ref);
  const s = ctx.style;

  const refresh = hasFlag(ctx.args, 'refresh');
  if (refresh) {
    await client.vitals.refresh(dev.id);
    if (!ctx.json) {
      ctx.stderr(
        `${s.dim(`Asked ${dev.name} for fresh vitals; they appear here once the device answers.`)}\n`,
      );
    }
  }

  const limitStr = getFlag(ctx.args, 'limit');
  const vitals = await client.vitals.list(
    dev.id,
    limitStr ? { limit: Number(limitStr) } : undefined,
  );

  if (ctx.json) {
    ctx.printJson({ device_id: dev.id, refreshed: refresh, vitals });
    return 0;
  }
  if (vitals.length === 0) {
    ctx.stdout(`${s.dim(`No vitals recorded for ${dev.name}.`)}\n`);
    return 0;
  }
  ctx.stdout(
    formatTable(
      ['RECORDED', 'UPTIME', 'MEMORY', 'SIGNAL', 'CLOUD DISCONNECTS', 'POWER'],
      vitals.map((v) => vitalsRow(v)),
      s,
    ) + '\n',
  );
  return 0;
}

function vitalsRow(record: DeviceVitalsRecord): string[] {
  const device = record.payload?.device ?? {};
  const pick = (obj: unknown, ...path: string[]): unknown => {
    let cur = obj;
    for (const key of path) {
      if (typeof cur !== 'object' || cur === null) return undefined;
      cur = (cur as Record<string, unknown>)[key];
    }
    return cur;
  };
  const num = (value: unknown): number | undefined =>
    typeof value === 'number' ? value : undefined;

  const uptime = num(pick(device, 'system', 'uptime'));
  const used = num(pick(device, 'system', 'memory', 'used'));
  const total = num(pick(device, 'system', 'memory', 'total'));
  const rssi = num(pick(device, 'network', 'signal', 'rssi'));
  const disconnects = num(pick(device, 'cloud', 'connection', 'disconnects'));
  const source = pick(device, 'power', 'source');
  const charge = num(pick(device, 'power', 'battery', 'charge'));

  return [
    formatRelativeTime(record.created_at),
    uptime !== undefined ? `${uptime}s` : '—',
    used !== undefined && total !== undefined
      ? `${formatBytes(used)} / ${formatBytes(total)}`
      : '—',
    rssi !== undefined ? `${rssi} dBm` : '—',
    disconnects !== undefined ? String(disconnects) : '—',
    [typeof source === 'string' ? source : '', charge !== undefined ? `${charge}%` : '']
      .filter(Boolean)
      .join(' ') || '—',
  ];
}
