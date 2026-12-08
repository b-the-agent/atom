#!/usr/bin/env bun
import { runCli } from './app.js';
import { autoUpdate } from './update.js';

const argv = process.argv.slice(2);

if (await autoUpdate(argv, process.env, (t) => process.stderr.write(t))) {
  const child = Bun.spawn([process.execPath, ...argv], {
    stdio: ['inherit', 'inherit', 'inherit'],
    env: { ...process.env, ATOM_NO_UPDATE: '1' },
  });
  for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP'] as const) {
    process.on(signal, () => child.kill(signal));
  }
  process.exit(await child.exited);
}

const exitCode = await runCli(argv);
process.exit(exitCode);
