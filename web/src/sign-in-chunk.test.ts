import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';

// The sign-in page (a pairing or invite link, cloud sign-in, a hand-off) loads from a chunk of its own, as the AI
// app consent and the trial offer do: the first bundle every page loads does not carry it
// (docs/internals/performance.md). Its route waits for the chunk with pageChunk, so a move to it keeps the current
// page on screen (routes-never-blank.test.tsx); sign-in-loader.test.tsx runs the loader.
test('the sign-in page loads from its own chunk', () => {
  const app = readFileSync('src/app.tsx', 'utf8');
  expect(app).not.toMatch(/from '\.\/features\/auth\/(redeem-route|handoff-sign-in|redeem-page|invite-page|cloud-sign-in|cloud-signup)'/);
  expect(app).toMatch(/const signInPart = lazyPart\(\(\) => import\('\.\/features\/auth\/sign-in-part'\)\);/);
  const route = app.slice(app.indexOf("path: '/sign-in',"), app.indexOf('component: function SignIn()'));
  expect(route).toMatch(/return pageChunk\(signInPart\)\(navigation\);/);
});
