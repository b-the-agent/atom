import type { Device, Fleet, UpdateFleetInput } from '@atom/sdk';
import { getFlag, hasFlag } from '../args.js';
import type { CommandContext } from '../context.js';
import { formatRelativeTime, formatTable, type Style } from '../format.js';
import { resolveDevice, resolveRelease } from '../resolve.js';

const USAGE = [
  'Usage: atom fleet list',
  '       atom fleet get <fleet>',
  '       atom fleet create <fleet> [--description <d>] [--platform <p>] [--auto-approve]',
  '       atom fleet update <fleet> [--name <new>] [--description <d>] [--platform <p>] [--auto-approve on|off]',
  '       atom fleet delete <fleet>',
  '       atom fleet release <fleet> <release>',
  '       atom fleet unrelease <fleet>',
  '       atom fleet add <fleet> <device...>',
  '       atom fleet lock <device> <release>',
  '       atom fleet unlock <device>',
  '       atom fleet approve|deny <device>',
].join('\n');

export async function runFleetCommand(ctx: CommandContext): Promise<number> {
  const sub = ctx.args.positionals[1] ?? 'list';
  const target = ctx.args.positionals[2];
  const rest = ctx.args.positionals.slice(3);
  const client = ctx.requireClient();
  const s = ctx.style;
  const done = (data: unknown, line: string): number => {
    if (ctx.json) {
      ctx.printJson(data);
    } else {
      ctx.stdout(`${s.green('✓')} ${line}\n`);
    }
    return 0;
  };

  if (sub === 'list' || sub === 'ls') {
    const fleets = await client.fleets.list();
    if (ctx.json) {
      ctx.printJson({ fleets });
      return 0;
    }
    if (fleets.length === 0) {
      ctx.stdout(`${s.dim('No fleets yet. Create one with `atom fleet create <name>`.')}\n`);
      return 0;
    }
    ctx.stdout(
      formatTable(
        ['FLEET', 'PLATFORM', 'DEVICES', 'RELEASED', 'ON RELEASE', 'QUARANTINE'],
        fleets.map((f) => [
          s.bold(f.name),
          f.platform || s.dim('any'),
          `${f.online_count}/${f.device_count} online`,
          f.firmware_release ? `v${f.firmware_release.version}` : s.dim('—'),
          f.firmware_release ? `${f.up_to_date_count}/${releasedCount(f)}` : s.dim('—'),
          f.quarantined_count > 0 ? s.yellow(String(f.quarantined_count)) : s.dim('0'),
        ]),
        s,
      ) + '\n',
    );
    return 0;
  }

  if (sub === 'get' || sub === 'show') {
    if (!target) throw new Error(USAGE);
    const [fleet, devices] = await Promise.all([
      client.fleets.get(target),
      client.devices.list({ fleet: target }),
    ]);
    if (ctx.json) {
      ctx.printJson({ fleet, devices });
      return 0;
    }
    ctx.stdout(formatFleet(fleet, devices, s));
    return 0;
  }

  if (sub === 'create') {
    if (!target) throw new Error(USAGE);
    const description = getFlag(ctx.args, 'description');
    const platform = getFlag(ctx.args, 'platform');
    const fleet = await client.fleets.create({
      name: target,
      ...(description !== undefined ? { description } : {}),
      ...(platform !== undefined ? { platform } : {}),
      ...(hasFlag(ctx.args, 'auto-approve') ? { auto_approve: true } : {}),
    });
    return done({ fleet }, `Created fleet ${s.bold(fleet.name)}`);
  }

  if (sub === 'update') {
    if (!target) throw new Error(USAGE);
    const patch: UpdateFleetInput = {};
    const name = getFlag(ctx.args, 'name');
    const description = getFlag(ctx.args, 'description');
    const platform = getFlag(ctx.args, 'platform');
    const autoApprove = getFlag(ctx.args, 'auto-approve');
    if (name !== undefined) patch.name = name;
    if (description !== undefined) patch.description = description;
    if (platform !== undefined) patch.platform = platform;
    if (autoApprove !== undefined) {
      if (!['on', 'off', 'true', 'false'].includes(autoApprove)) {
        throw new Error('--auto-approve takes on or off.');
      }
      patch.auto_approve = autoApprove === 'on' || autoApprove === 'true';
    }
    if (Object.keys(patch).length === 0) throw new Error(USAGE);
    const fleet = await client.fleets.update(target, patch);
    return done({ fleet }, `Updated fleet ${s.bold(fleet.name)}`);
  }

  if (sub === 'delete' || sub === 'rm') {
    if (!target) throw new Error(USAGE);
    await client.fleets.delete(target);
    return done({ deleted: true, fleet: target }, `Deleted fleet ${s.bold(target)}`);
  }

  if (sub === 'release') {
    const ref = rest[0];
    if (!target || !ref) throw new Error(USAGE);
    const release = await resolveRelease(client, ref, target);
    const res = await client.fleets.release(target, release.id);
    return done(
      res,
      `Released v${release.version} to ${s.bold(target)}; ${res.deployments.length} device(s) started updating`,
    );
  }

  if (sub === 'unrelease') {
    if (!target) throw new Error(USAGE);
    const fleet = await client.fleets.unrelease(target);
    return done({ fleet }, `${s.bold(target)} no longer keeps its devices on released firmware`);
  }

  if (sub === 'add') {
    if (!target || rest.length === 0) throw new Error(USAGE);
    const devices = await Promise.all(rest.map((ref) => resolveDevice(client, ref)));
    const res = await client.fleets.addDevices(
      target,
      devices.map((d) => d.id),
    );
    return done(
      res,
      `Added ${devices.length} device(s) to ${s.bold(target)}; ${res.deployments.length} started updating`,
    );
  }

  if (sub === 'lock') {
    const ref = rest[0];
    if (!target || !ref) throw new Error(USAGE);
    const device = await resolveDevice(client, target);
    const release = await resolveRelease(client, ref, device.fleet);
    const res = await client.devices.lock(device.id, release.id);
    return done(
      res,
      `Locked ${s.bold(device.name)} to v${release.version}${res.deployment ? '; it started updating' : ''}`,
    );
  }

  if (sub === 'unlock') {
    if (!target) throw new Error(USAGE);
    const device = await resolveDevice(client, target);
    const res = await client.devices.unlock(device.id);
    return done(res, `Unlocked ${s.bold(device.name)}; it follows ${device.fleet} again`);
  }

  if (sub === 'approve' || sub === 'deny') {
    if (!target) throw new Error(USAGE);
    const device = await resolveDevice(client, target);
    const updated =
      sub === 'approve' ? await client.devices.approve(device.id) : await client.devices.deny(device.id);
    return done(
      { device: updated },
      `${sub === 'approve' ? 'Approved' : 'Denied'} ${s.bold(device.name)}`,
    );
  }

  throw new Error(USAGE);
}

function releasedCount(fleet: Fleet): number {
  return fleet.device_count - fleet.development_count - fleet.locked_count;
}

function formatFleet(fleet: Fleet, devices: Device[], s: Style): string {
  const lines = [
    `${s.bold(fleet.name)}${fleet.description ? ` ${s.dim(`— ${fleet.description}`)}` : ''}`,
    `  platform     ${fleet.platform || s.dim('any')}`,
    `  released     ${fleet.firmware_release ? `v${fleet.firmware_release.version}` : s.dim('nothing')}`,
    `  devices      ${fleet.online_count}/${fleet.device_count} online, ${fleet.up_to_date_count} on release, ${fleet.development_count} in development, ${fleet.locked_count} locked`,
    `  new devices  ${fleet.auto_approve ? 'approved automatically' : 'wait in quarantine'}`,
    '',
  ];
  if (devices.length === 0) {
    lines.push(s.dim('No devices.'));
    return `${lines.join('\n')}\n`;
  }
  lines.push(
    formatTable(
      ['ID', 'DEVICE', 'FIRMWARE', 'STATE', 'LAST SEEN'],
      devices.map((d) => [
        String(d.id),
        s.bold(d.name),
        `v${d.firmware_version}`,
        deviceState(d, s),
        d.online ? s.green('online') : formatRelativeTime(d.last_seen_at),
      ]),
      s,
    ),
  );
  return `${lines.join('\n')}\n`;
}

function deviceState(d: Device, s: Style): string {
  if (d.approval === 'quarantined') return s.yellow('quarantined');
  if (d.approval === 'denied') return s.red('denied');
  if (d.locked_release_id) return `locked to release ${d.locked_release_id}`;
  if (d.development) return 'development';
  return s.dim('follows fleet');
}
