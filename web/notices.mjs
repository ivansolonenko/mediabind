// Writes the license notices of the packages the page is built from:
//   node notices.mjs [output folder, default dist]
// It follows "dependencies" only, and may list more than ends up in the bundle.
import { existsSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = dirname(fileURLToPath(import.meta.url));
const manifest = (dir) => JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8'));

// Where Node would find the package "name", looking from "from".
function locate(name, from) {
  for (let dir = from; ; dir = dirname(dir)) {
    const found = join(dir, 'node_modules', name);
    if (existsSync(join(found, 'package.json'))) return found;
    if (dir === dirname(dir)) throw new Error(`${name} is not installed; run npm ci`);
  }
}

const seen = new Map(); // "name version" -> folder
function walk(dir) {
  for (const name of Object.keys(manifest(dir).dependencies ?? {})) {
    const found = locate(name, dir);
    const id = `${name} ${manifest(found).version}`;
    if (seen.has(id)) continue;
    seen.set(id, found);
    walk(found);
  }
}
walk(root);

const sections = [...seen].sort(([a], [b]) => a.localeCompare(b)).map(([id, dir]) => {
  const texts = readdirSync(dir)
    .filter((f) => /^(licen[sc]e|copying|notice)/i.test(f))
    .sort()
    .map((f) => readFileSync(join(dir, f), 'utf8').trim());
  if (!texts.length) {
    console.warn(`warning: no license file for ${id}`);
    texts.push(`License: ${manifest(dir).license ?? 'not stated'} (the package has no license file)`);
  }
  return `${'-'.repeat(72)}\n${id}\n\n${texts.join('\n\n')}\n`;
});

const out = join(root, process.argv[2] ?? 'dist', 'THIRD_PARTY_NOTICES.txt');
writeFileSync(out, `Third-party software in MediaBind\n\n${sections.join('\n')}`);
