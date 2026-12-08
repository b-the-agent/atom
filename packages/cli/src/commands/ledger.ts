import type { LedgerDirection, LedgerScope } from '@diy-deviceos/sdk';
import { getFlag, hasFlag } from '../args.js';
import type { CommandContext } from '../context.js';
import { formatRelativeTime, formatTable } from '../format.js';
import { parseTypedValue } from '../resolve.js';

const USAGE = [
  'Usage: atom ledger list',
  '       atom ledger get <name> [scope]',
  '       atom ledger set <name> <scope> <json|key=value...> [--merge]',
  '       atom ledger create <name> --scope device|fleet|team --direction cloud_to_device|device_to_cloud [--description <d>]',
  '       atom ledger delete <name> [scope]',
].join('\n');

export async function runLedgerCommand(ctx: CommandContext): Promise<number> {
  const sub = ctx.args.positionals[1] ?? 'list';
  const name = ctx.args.positionals[2];
  const scope = ctx.args.positionals[3];
  const client = ctx.requireClient();
  const s = ctx.style;

  if (sub === 'list' || sub === 'ls') {
    const ledgers = await client.ledgers.list();
    if (ctx.json) {
      ctx.printJson({ ledgers });
      return 0;
    }
    if (ledgers.length === 0) {
      ctx.stdout(`${s.dim('No ledgers found.')}\n`);
      return 0;
    }
    ctx.stdout(
      formatTable(
        ['NAME', 'SCOPE', 'DIRECTION', 'DESCRIPTION'],
        ledgers.map((l) => [
          s.bold(l.name),
          l.scope,
          l.direction,
          l.description || s.dim('—'),
        ]),
        s,
      ) + '\n',
    );
    return 0;
  }

  if (sub === 'get' || sub === 'show') {
    if (!name) throw new Error(USAGE);
    if (scope !== undefined) {
      const instance = await client.ledgers.instances.get(name, scope);
      if (ctx.json) {
        ctx.printJson({ instance });
      } else {
        ctx.stdout(`${JSON.stringify(instance.data, null, 2)}\n`);
      }
      return 0;
    }
    const [ledger, instances] = await Promise.all([
      client.ledgers.get(name),
      client.ledgers.instances.list(name),
    ]);
    if (ctx.json) {
      ctx.printJson({ ledger, instances });
      return 0;
    }
    ctx.stdout(
      `${s.bold(ledger.name)} ${s.dim(`(${ledger.scope}, ${ledger.direction})`)}\n`,
    );
    if (ledger.description) {
      ctx.stdout(`  ${ledger.description}\n`);
    }
    if (instances.length === 0) {
      ctx.stdout(`${s.dim('No instances.')}\n`);
      return 0;
    }
    ctx.stdout(
      formatTable(
        ['SCOPE', 'UPDATED', 'DATA'],
        instances.map((i) => [
          s.bold(i.scope),
          formatRelativeTime(i.updated_at),
          JSON.stringify(i.data),
        ]),
        s,
      ) + '\n',
    );
    return 0;
  }

  if (sub === 'set') {
    const values = ctx.args.positionals.slice(4);
    if (!name || !scope || values.length === 0) throw new Error(USAGE);
    const data = parseLedgerData(values);
    const mode = hasFlag(ctx.args, 'merge') ? 'merge' : 'replace';
    const instance = await client.ledgers.instances.set(name, scope, data, {
      mode,
    });
    if (ctx.json) {
      ctx.printJson({ instance });
      return 0;
    }
    ctx.stdout(
      `${s.green('✓')} ${mode === 'merge' ? 'Merged into' : 'Set'} ${s.bold(name)}/${s.cyan(scope)}: ${JSON.stringify(instance.data ?? data)}\n`,
    );
    return 0;
  }

  if (sub === 'create') {
    const ledgerScope = getFlag(ctx.args, 'scope') as LedgerScope | undefined;
    const direction = getFlag(ctx.args, 'direction') as
      | LedgerDirection
      | undefined;
    if (!name || !ledgerScope || !direction) throw new Error(USAGE);
    const description = getFlag(ctx.args, 'description');
    const ledger = await client.ledgers.create({
      name,
      scope: ledgerScope,
      direction,
      ...(description !== undefined ? { description } : {}),
    });
    if (ctx.json) {
      ctx.printJson({ ledger });
      return 0;
    }
    ctx.stdout(
      `${s.green('✓')} Created ledger ${s.bold(ledger.name)} ${s.dim(`(${ledger.scope}, ${ledger.direction})`)}\n`,
    );
    return 0;
  }

  if (sub === 'delete' || sub === 'rm') {
    if (!name) throw new Error(USAGE);
    if (scope !== undefined) {
      await client.ledgers.instances.delete(name, scope);
    } else {
      await client.ledgers.delete(name);
    }
    if (ctx.json) {
      ctx.printJson({ deleted: true, name, ...(scope !== undefined ? { scope } : {}) });
    } else {
      ctx.stdout(
        `${s.green('✓')} Deleted ${scope !== undefined ? `instance ${s.bold(name)}/${s.cyan(scope)}` : `ledger ${s.bold(name)}`}\n`,
      );
    }
    return 0;
  }

  throw new Error(
    `Unknown ledger subcommand "${sub}". Use: list, get, set, create, delete.`,
  );
}

function parseLedgerData(values: string[]): Record<string, unknown> {
  const first = values[0]!;
  if (values.length === 1 && first.trim().startsWith('{')) {
    const parsed: unknown = JSON.parse(first);
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
      throw new Error('Ledger data must be a JSON object.');
    }
    return parsed as Record<string, unknown>;
  }
  const data: Record<string, unknown> = {};
  for (const item of values) {
    const eq = item.indexOf('=');
    if (eq <= 0) {
      throw new Error(`Invalid key=value pair: "${item}"`);
    }
    data[item.slice(0, eq)] = parseTypedValue(item.slice(eq + 1));
  }
  return data;
}
