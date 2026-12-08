export interface ParsedArgs {
  positionals: string[];
  flags: Map<string, string[]>;
  booleans: Set<string>;
}

const VALUE_FLAGS = new Set([
  'url',
  'token',
  'name',
  'fleet',
  'platform',
  'firmware',
  'firmware-version',
  'metadata',
  'scope',
  'device',
  'device-id',
  'release',
  'release-id',
  'limit',
  'timeout',
  'ttl',
  'content-type',
  'direction',
  'description',
  'version',
  'notes',
  'project',
  'port',
  'baud',
  'ssid',
  'pass',
  'password',
  'var',
  'fn',
  'env',
  'prefix',
  'wave',
  'file',
  'note',
  'tag',
  'status',
  'auto-approve',
]);

const SHORT_MAP: Record<string, string> = {
  h: 'help',
  v: 'version',
  j: 'json',
  u: 'url',
  t: 'token',
  f: 'fleet',
  p: 'platform',
  n: 'notes',
  d: 'device',
  w: 'watch',
};

const BOOLEAN_FLAGS = new Set([
  'help',
  'json',
  'no-color',
  'no-browser',
  'private',
  'sse',
  'watch',
  'online-only',
  'force',
  'refresh',
  'merge',
  'safe-mode',
  'factory',
  'wait',
  'yes',
]);

export function parseArgs(argv: string[]): ParsedArgs {
  const positionals: string[] = [];
  const flags = new Map<string, string[]>();
  const booleans = new Set<string>();

  const pushFlag = (key: string, val: string): void => {
    const existing = flags.get(key);
    if (existing) {
      existing.push(val);
    } else {
      flags.set(key, [val]);
    }
  };

  let stopFlags = false;
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]!;
    if (stopFlags) {
      positionals.push(arg);
      continue;
    }
    if (arg === '--') {
      stopFlags = true;
      continue;
    }
    if (arg.startsWith('--')) {
      const eq = arg.indexOf('=');
      if (eq !== -1) {
        const key = arg.slice(2, eq);
        const val = arg.slice(eq + 1);
        pushFlag(key, val);
      } else {
        const key = arg.slice(2);
        if (BOOLEAN_FLAGS.has(key)) {
          booleans.add(key);
        } else if (VALUE_FLAGS.has(key)) {
          const next = argv[i + 1];
          if (next !== undefined && !next.startsWith('-')) {
            pushFlag(key, next);
            i += 1;
          } else {
            // Flag like --version with no value at root level
            booleans.add(key);
          }
        } else {
          const next = argv[i + 1];
          if (next !== undefined && !next.startsWith('-')) {
            pushFlag(key, next);
            i += 1;
          } else {
            booleans.add(key);
          }
        }
      }
      continue;
    }
    if (arg.startsWith('-') && arg.length === 2) {
      const short = arg.slice(1);
      const mapped = SHORT_MAP[short] ?? short;
      if (BOOLEAN_FLAGS.has(mapped)) {
        booleans.add(mapped);
      } else if (VALUE_FLAGS.has(mapped)) {
        const next = argv[i + 1];
        if (next !== undefined && !next.startsWith('-')) {
          pushFlag(mapped, next);
          i += 1;
        } else {
          booleans.add(mapped);
        }
      } else {
        booleans.add(mapped);
      }
      continue;
    }
    positionals.push(arg);
  }

  return { positionals, flags, booleans };
}

export function getFlag(parsed: ParsedArgs, ...names: string[]): string | undefined {
  for (const name of names) {
    const vals = parsed.flags.get(name);
    if (vals && vals.length > 0) {
      return vals[vals.length - 1];
    }
  }
  return undefined;
}

export function getFlags(parsed: ParsedArgs, name: string): string[] {
  return parsed.flags.get(name) ?? [];
}

export function hasFlag(parsed: ParsedArgs, ...names: string[]): boolean {
  for (const name of names) {
    if (parsed.booleans.has(name) || parsed.flags.has(name)) {
      return true;
    }
  }
  return false;
}
