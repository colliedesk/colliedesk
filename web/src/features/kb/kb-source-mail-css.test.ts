import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from 'vitest';

const css = readFileSync(join(process.cwd(), 'src/features/kb/kb.css'), 'utf8');

// jsdom does no layout, so this reads the rules that keep a forwarded mail's sender and date inside the 300 px column.
const rule = (selector: string) => css.split('\n').find((line) => line.startsWith(selector));

test('a forwarded mail\'s long name, address or date wraps anywhere inside the Sources box instead of widening it', () => {
  expect(rule('.kb-source-mail {')).toContain('grid-template-columns: auto minmax(0, 1fr)');
  const value = rule('.kb-source-mail dd {');
  expect(value).toContain('min-width: 0');
  expect(value).toContain('overflow-wrap: anywhere');
  expect(rule('.kb-source-mail .kb-source-address {')).toContain('display: block');
});
