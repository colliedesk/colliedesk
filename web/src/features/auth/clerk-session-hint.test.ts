import { expect, test } from 'vitest';
import { clerkNeededNow } from './clerk-session-hint';

const plain = { hash: '', cookie: '', workspace: undefined, anotherEmail: false };

test.each([
  ['a first visit', plain, false],
  ['an unrelated cookie', { ...plain, cookie: 'theme=dark; ph_x=1' }, false],
  ['a Clerk session that ended (__client_uat=0)', { ...plain, cookie: '__client_uat=0' }, false],
  ['suffixed cookies, all ended', { ...plain, cookie: '__client_uat=0; __client_uat_Ab1=0' }, false],
  ['a live Clerk session', { ...plain, cookie: 'theme=dark; __client_uat=1766600000' }, true],
  ['a live session under a suffixed cookie', { ...plain, cookie: '__client_uat=0; __client_uat_Ab1=1766600000' }, true],
  ['coming back from Google', { ...plain, hash: '#/sso-callback' }, true],
  ['a later step of Clerk', { ...plain, hash: '#/factor-one' }, true],
  ['another fragment', { ...plain, hash: '#top' }, false],
  ['a workspace chosen ahead', { ...plain, workspace: 'acme' }, true],
  ['another email', { ...plain, anotherEmail: true }, true],
] as const)('%s', (_name, input, needed) => {
  expect(clerkNeededNow(input)).toBe(needed);
});
