// @vitest-environment node
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { expect, test } from 'vitest';

const at = (p: string) => new URL('../' + p, import.meta.url);
const sources = readdirSync(at('src'), { recursive: true, encoding: 'utf8' })
  .filter((f) => f.endsWith('.vue'))
  .map((f) => readFileSync(at('src/' + f), 'utf8'))
  .join('\n');

// A missing class or file would silently draw nothing.
test('every icon the page draws has a class and a file', () => {
  const used = new Set([
    ...[...sources.matchAll(/icon: '([a-z-]+)'/g)].map((m) => m[1]), // the theme button
    ...[...sources.matchAll(/bi-icon icon-([a-z-]+)/g)].map((m) => m[1]),
  ]);
  expect([...used].sort()).toEqual(['circle-half', 'film', 'layout-sidebar', 'moon-stars-fill', 'sun-fill', 'tv']);
  const css = readFileSync(at('src/app.css'), 'utf8');
  for (const name of used) expect(css, `no .icon-${name} class`).toContain(`.icon-${name} {`);
  for (const name of [...used, 'collection-play-fill']) { // the last one is the sign-in page's
    expect(css, `app.css does not draw ${name}`).toContain(`url('@icons/${name}.svg')`);
    expect(existsSync(at(`node_modules/bootstrap-icons/icons/${name}.svg`)), `no file for ${name}`).toBe(true);
  }
});
