import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from 'vitest';

const css = readFileSync(join(process.cwd(), 'src/features/settings/import-portal-home.css'), 'utf8');

// jsdom does no layout, so these read the rules the card needs in a real browser (smoke of #803 at 390 px).
test('the card\'s way on to Brand is a 44 px target on a touch screen and a narrow window', () => {
  const touch = css.match(/@media \(pointer: coarse\), \(max-width: 44rem\) \{([^}]*\}[^}]*)\}/);
  expect(touch?.[1]).toContain('.import-portal-home > a');
  expect(touch?.[1]).toContain('min-height: var(--touch)');
});

test('the links not copied are a bulleted list, each with room from the next', () => {
  const list = css.split('\n').find((line) => line.startsWith('.import-portal-home ul {'));
  expect(list).toContain('list-style: disc');
  expect(list).toMatch(/padding-left: /);
  expect(list).toMatch(/gap: /);
});
