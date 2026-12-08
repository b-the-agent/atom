import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { homedir } from 'node:os';
import { dirname, join } from 'node:path';

export interface CliConfig {
  url?: string;
  token?: string;
}

export interface ResolvedConfig {
  url: string;
  token: string;
  source: {
    url: 'flag' | 'env' | 'config' | 'default';
    token: 'flag' | 'env' | 'config' | 'none';
  };
  configPath: string;
}

export function getConfigPath(env: Record<string, string | undefined> = process.env): string {
  if (env.ATOM_CONFIG && env.ATOM_CONFIG.trim() !== '') {
    return env.ATOM_CONFIG.trim();
  }
  if (env.DEVICEOS_CONFIG && env.DEVICEOS_CONFIG.trim() !== '') {
    return env.DEVICEOS_CONFIG.trim();
  }
  const base =
    env.XDG_CONFIG_HOME && env.XDG_CONFIG_HOME.trim() !== ''
      ? env.XDG_CONFIG_HOME.trim()
      : join(homedir(), '.config');
  return join(base, 'atom', 'config.json');
}

export async function readConfig(configPath = getConfigPath()): Promise<CliConfig> {
  try {
    const raw = await readFile(configPath, 'utf8');
    const parsed = JSON.parse(raw) as unknown;
    if (typeof parsed !== 'object' || parsed === null) {
      return {};
    }
    const obj = parsed as Record<string, unknown>;
    return {
      ...(typeof obj.url === 'string' && obj.url ? { url: obj.url } : {}),
      ...(typeof obj.token === 'string' && obj.token ? { token: obj.token } : {}),
    };
  } catch {
    return {};
  }
}

export async function writeConfig(
  patch: CliConfig,
  configPath = getConfigPath(),
): Promise<CliConfig> {
  const existing = await readConfig(configPath);
  const next: CliConfig = {
    ...existing,
    ...(patch.url !== undefined ? { url: patch.url.replace(/\/+$/, '') } : {}),
    ...(patch.token !== undefined ? { token: patch.token } : {}),
  };
  await mkdir(dirname(configPath), { recursive: true });
  await writeFile(configPath, `${JSON.stringify(next, null, 2)}\n`, {
    mode: 0o600,
  });
  return next;
}

export async function resolveConfig(opts: {
  flagUrl?: string;
  flagToken?: string;
  env?: Record<string, string | undefined>;
}): Promise<ResolvedConfig> {
  const env = opts.env ?? process.env;
  const configPath = getConfigPath(env);
  const file = await readConfig(configPath);

  let url = 'https://atom.raygen.dev';
  let urlSource: ResolvedConfig['source']['url'] = 'default';
  if (opts.flagUrl) {
    url = opts.flagUrl.replace(/\/+$/, '');
    urlSource = 'flag';
  } else if (env.ATOM_URL) {
    url = env.ATOM_URL.replace(/\/+$/, '');
    urlSource = 'env';
  } else if (env.DEVICEOS_URL) {
    url = env.DEVICEOS_URL.replace(/\/+$/, '');
    urlSource = 'env';
  } else if (file.url) {
    url = file.url.replace(/\/+$/, '');
    urlSource = 'config';
  }

  let token = '';
  let tokenSource: ResolvedConfig['source']['token'] = 'none';
  if (opts.flagToken) {
    token = opts.flagToken;
    tokenSource = 'flag';
  } else if (env.ATOM_TOKEN) {
    token = env.ATOM_TOKEN;
    tokenSource = 'env';
  } else if (env.DEVICEOS_TOKEN) {
    token = env.DEVICEOS_TOKEN;
    tokenSource = 'env';
  } else if (file.token) {
    token = file.token;
    tokenSource = 'config';
  }

  return {
    url,
    token,
    source: { url: urlSource, token: tokenSource },
    configPath,
  };
}

export function maskToken(token: string): string {
  if (!token) return '(not set)';
  if (token.length <= 10) return `${token.slice(0, 3)}***`;
  return `${token.slice(0, 6)}...${token.slice(-4)}`;
}
