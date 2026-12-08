import { createInterface } from 'node:readline/promises';
import { stdin as defaultStdin, stdout as defaultStdout } from 'node:process';
import { getFlag } from '../args.js';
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
  const interactive = ctx.isTTY || Boolean(ctx.prompt);
  let url = getFlag(ctx.args, 'url');
  let token = getFlag(ctx.args, 'token');

  if (!url) {
    url = interactive
      ? (await ask(`Server URL [${ctx.config.url}]: `)) || ctx.config.url
      : ctx.config.url;
  }
  url = url.replace(/\/+$/, '');

  if (!token && interactive) {
    token = await ask('API token (create one under Team settings → API tokens): ');
  }
  if (!token) {
    throw new Error(
      `Missing token. Create one at ${url}/settings and pass --token <tok>.`,
    );
  }

  await writeConfig({ url, token }, ctx.config.configPath);

  if (ctx.json) {
    ctx.printJson({
      logged_in: true,
      url,
      token: maskToken(token),
      config_path: ctx.config.configPath,
    });
  } else {
    const s = ctx.style;
    ctx.stdout(`${s.green('✓')} Logged in to ${s.cyan(url)}\n`);
    ctx.stdout(`  Config: ${s.dim(ctx.config.configPath)}\n`);
  }
  return 0;
}
