import { createInterface } from 'node:readline/promises';
import { stdin as defaultStdin, stdout as defaultStdout } from 'node:process';
import { getFlag, hasFlag } from '../args.js';
import { maskToken, writeConfig } from '../config.js';
import type { CommandContext } from '../context.js';

async function defaultPrompt(question: string): Promise<string> {
  const rl = createInterface({ input: defaultStdin, output: defaultStdout });
  try {
    return (await rl.question(question)).trim();
  } finally {
    rl.close();
  }
}

export async function runConfigCommand(ctx: CommandContext): Promise<number> {
  const sub = ctx.args.positionals[1] ?? 'show';

  if (sub === 'path') {
    if (ctx.json) {
      ctx.printJson({ path: ctx.config.configPath });
    } else {
      ctx.stdout(`${ctx.config.configPath}\n`);
    }
    return 0;
  }

  if (sub === 'show') {
    if (ctx.json) {
      ctx.printJson({
        config_path: ctx.config.configPath,
        url: ctx.config.url,
        token: ctx.config.token ? maskToken(ctx.config.token) : null,
        token_configured: Boolean(ctx.config.token),
        source: ctx.config.source,
      });
      return 0;
    }

    const s = ctx.style;
    ctx.stdout(`${s.bold('Atom Configuration')}\n`);
    ctx.stdout(`  Path:   ${s.dim(ctx.config.configPath)}\n`);
    ctx.stdout(
      `  URL:    ${s.cyan(ctx.config.url)} ${s.dim(`(${ctx.config.source.url})`)}\n`,
    );
    ctx.stdout(
      `  Token:  ${ctx.config.token ? s.green(maskToken(ctx.config.token)) : s.yellow('(not set)')} ${s.dim(`(${ctx.config.source.token})`)}\n`,
    );
    return 0;
  }

  if (sub === 'set') {
    const url = getFlag(ctx.args, 'url');
    const token = getFlag(ctx.args, 'token');
    if (!url && !token) {
      throw new Error(
        'Usage: atom config set [--url <url>] [--token <token>]',
      );
    }
    const updated = await writeConfig(
      {
        ...(url ? { url } : {}),
        ...(token ? { token } : {}),
      },
      ctx.config.configPath,
    );
    if (ctx.json) {
      ctx.printJson({
        saved: true,
        path: ctx.config.configPath,
        url: updated.url ?? null,
        token_configured: Boolean(updated.token),
      });
    } else {
      ctx.stdout(
        `${ctx.style.green('✓')} Saved configuration to ${ctx.style.dim(ctx.config.configPath)}\n`,
      );
      if (url) ctx.stdout(`  URL:   ${ctx.style.cyan(updated.url ?? '')}\n`);
      if (token) {
        ctx.stdout(`  Token: ${ctx.style.green(maskToken(updated.token ?? ''))}\n`);
      }
    }
    return 0;
  }

  throw new Error(`Unknown config subcommand "${sub}". Use: set, show, path.`);
}

export async function runLoginCommand(ctx: CommandContext): Promise<number> {
  const ask = ctx.prompt ?? defaultPrompt;
  let url = getFlag(ctx.args, 'url');
  let token = getFlag(ctx.args, 'token');
  const bootstrap = hasFlag(ctx.args, 'bootstrap');
  const tokenName = getFlag(ctx.args, 'name') ?? 'atom-cli';

  if (!url) {
    if (ctx.isTTY || ctx.prompt) {
      const answer = await ask(`Server URL [${ctx.config.url}]: `);
      url = answer || ctx.config.url;
    } else {
      url = ctx.config.url;
    }
  }
  url = url.replace(/\/+$/, '');

  let bootstrapped = false;
  if (bootstrap) {
    const fetchFn = ctx.fetchImpl ?? globalThis.fetch;
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      Accept: 'application/json',
    };
    if (token || ctx.config.token) {
      headers.Authorization = `Bearer ${token || ctx.config.token}`;
    }
    const res = await fetchFn(`${url}/api/v1/tokens`, {
      method: 'POST',
      headers,
      body: JSON.stringify({ name: tokenName, scope: 'admin' }),
    });
    const text = await res.text();
    let parsed: Record<string, unknown> = {};
    try {
      parsed = JSON.parse(text) as Record<string, unknown>;
    } catch {
      // ignore
    }
    if (!res.ok) {
      const msg =
        typeof parsed.error === 'string'
          ? parsed.error
          : `HTTP ${res.status} bootstrapping admin token`;
      throw new Error(msg);
    }
    if (typeof parsed.plaintext !== 'string' || !parsed.plaintext) {
      throw new Error('Server did not return a plaintext token.');
    }
    token = parsed.plaintext;
    bootstrapped = true;
  }

  if (!token) {
    if (ctx.isTTY || ctx.prompt) {
      const answer = await ask(
        'API Token (leave blank to bootstrap first admin token): ',
      );
      if (answer) {
        token = answer;
      } else {
        const fetchFn = ctx.fetchImpl ?? globalThis.fetch;
        const res = await fetchFn(`${url}/api/v1/tokens`, {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
          },
          body: JSON.stringify({ name: tokenName, scope: 'admin' }),
        });
        const data = (await res.json()) as Record<string, unknown>;
        if (!res.ok || typeof data.plaintext !== 'string') {
          throw new Error(
            typeof data.error === 'string'
              ? data.error
              : `Bootstrap failed (HTTP ${res.status}). Pass --token <tok>.`,
          );
        }
        token = data.plaintext;
        bootstrapped = true;
      }
    } else {
      throw new Error(
        'Missing token. Pass --token <tok> or --bootstrap in non-interactive mode.',
      );
    }
  }

  await writeConfig({ url, token }, ctx.config.configPath);

  if (ctx.json) {
    ctx.printJson({
      logged_in: true,
      bootstrapped,
      url,
      token: maskToken(token),
      ...(bootstrapped ? { plaintext: token } : {}),
      config_path: ctx.config.configPath,
    });
  } else {
    const s = ctx.style;
    ctx.stdout(
      `${s.green('✓')} Logged in to ${s.cyan(url)}${bootstrapped ? ' (bootstrapped admin token)' : ''}\n`,
    );
    ctx.stdout(`  Config: ${s.dim(ctx.config.configPath)}\n`);
    if (bootstrapped) {
      ctx.stdout(`  Token:  ${s.yellow(token)}\n`);
    }
  }
  return 0;
}
