// Builds the client applications into dist/ (stack.md S5): one bundle per
// application, ES2020 for the Chrome 88 baseline (D16), plus the pages, the
// stylesheet, the text catalogs and the guides of docs/ (guides.mjs). Run with
// the portable Node in tools/node: `node build.mjs` from this directory, or `go generate ./web`.
import * as esbuild from 'esbuild';
import { cpSync, mkdirSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { guides } from './guides.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const dist = join(here, 'dist');
const watch = process.argv.includes('--watch');

// Converted before dist/ is emptied: a mistake in a guide stops the build here and leaves the last good one.
const guideGroups = guides(join(here, '..', 'docs'));

rmSync(dist, { recursive: true, force: true });
mkdirSync(dist, { recursive: true });
writeFileSync(join(dist, '.gitkeep'), '');

const apps = ['device', 'head', 'display', 'organizer', 'results'];
const ctx = await esbuild.context({
  entryPoints: Object.fromEntries(apps.map((a) => [a, join(here, 'apps', a, 'main.tsx')])),
  bundle: true,
  format: 'iife',
  target: 'es2020',
  jsx: 'automatic',
  jsxImportSource: 'preact',
  outdir: dist,
  sourcemap: true,
  minify: !watch,
  logLevel: 'info',
  define: { 'process.env.NODE_ENV': watch ? '"development"' : '"production"' },
});

for (const f of readdirSync(join(here, 'pages'))) cpSync(join(here, 'pages', f), join(dist, f));
cpSync(join(here, 'styles'), dist, { recursive: true });
cpSync(join(here, 'text'), join(dist, 'text'), { recursive: true });
writeFileSync(join(dist, 'guides.json'), JSON.stringify(guideGroups));

if (watch) {
  await ctx.watch();
  console.log('watching');
} else {
  await ctx.rebuild();
  await ctx.dispose();
}
