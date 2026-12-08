// Builds the binaries and manifest the Atom server hosts under /cli, which
// installed CLIs update themselves from. Usage: bun run build:release [outDir]
import { $ } from 'bun';
import { createHash } from 'node:crypto';
import { copyFile, mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const targets = ['darwin-arm64', 'darwin-x64', 'linux-x64', 'linux-arm64'];
const root = resolve(import.meta.dir, '..');
const out = resolve(process.argv[2] ?? join(root, 'dist/release'));
const sha256 = (data: string | Uint8Array) => createHash('sha256').update(data).digest('hex');

// The build ID is the bundled code's hash, so any change to the CLI or SDK
// ships as a new build and an unchanged deploy leaves installed CLIs alone.
const bundle = await Bun.build({ entrypoints: [join(root, 'src/cli.ts')], target: 'bun' });
if (!bundle.success) throw new AggregateError(bundle.logs, 'bundle failed');
const build = sha256(await bundle.outputs[0]!.text()).slice(0, 12);

const work = await mkdtemp(join(tmpdir(), 'atom-release-'));
await mkdir(out, { recursive: true });

const manifest: { build: string; targets: Record<string, { path: string; sha256: string }> } = {
  build,
  targets: {},
};
for (const target of targets) {
  const binary = join(work, `atom-${target}`);
  await $`bun build ${join(root, 'src/cli.ts')} --compile --minify --target=bun-${target} --define ${`ATOM_CLI_BUILD="${build}"`} --outfile ${binary}`.quiet();

  const gz = Bun.gzipSync(await readFile(binary), { level: 9 });
  const path = `atom-${target}.gz`;
  await writeFile(join(out, path), gz);
  manifest.targets[target] = { path, sha256: sha256(gz) };
}

await copyFile(join(root, 'install.sh'), join(out, 'install.sh'));
await writeFile(join(out, 'manifest.json'), `${JSON.stringify(manifest, null, 2)}\n`);
await rm(work, { recursive: true, force: true });

console.log(`atom build ${build} → ${out}`);
