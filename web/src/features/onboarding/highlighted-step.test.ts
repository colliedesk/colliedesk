import { expect, test } from 'vitest';
import { permissionsOf } from '../../test-roles';
import { setupProgress } from '../../test-setup-progress';
import { highlightedStep, quickStartCount } from './setup-steps';

const admin = { permissions: permissionsOf('admin') };
const agent = { permissions: permissionsOf('agent') };
const planDone = { email: 'working', import: 'done', invite: 'joined', saved_replies: 'added', tags: 'done', first_reply: 'sent' };

test('a workspace with nothing set up highlights the email step', () => {
  expect(highlightedStep(setupProgress(), admin, false)).toBe('email');
});

test('an address that waits for its first email is still the highlighted step, as in Quick start', () => {
  expect(highlightedStep(setupProgress({ email: 'waiting' }), admin, false)).toBe('email');
});

test('the plan goes in its order: email, the import, the invites, saved replies, tags, the first reply', () => {
  expect(highlightedStep(setupProgress({ email: 'working' }), admin, false)).toBe('import');
  expect(highlightedStep(setupProgress({ email: 'working', import: 'done' }), admin, false)).toBe('invite');
  expect(highlightedStep(setupProgress({ email: 'working', import: 'done', invite: 'joined' }), admin, false)).toBe('saved_replies');
  expect(highlightedStep(setupProgress({ email: 'working', import: 'done', invite: 'joined', saved_replies: 'added', tags: 'some' }), admin, false)).toBe('tags');
});

test('a step the answers leave out of the plan is not offered: no import for email only', () => {
  expect(highlightedStep(setupProgress({ email: 'working' }, { plan: ['email', 'saved_replies', 'tags', 'first_reply'] }), admin, false)).toBe('saved_replies');
});

test('a dismissed step is passed over, and counts as done', () => {
  const progress = setupProgress({ email: 'working', import: 'dismissed' });
  expect(highlightedStep(progress, admin, false)).toBe('invite');
  expect(quickStartCount(progress, admin, true)).toMatchObject({ done: 2, total: 6 });
});

test('once the plan is done, the offers follow, unless the person skipped them; Quick start has nothing left', () => {
  expect(highlightedStep(setupProgress(planDone), admin, false)).toBe('ai_drafts');
  expect(highlightedStep(setupProgress(planDone), admin, true)).toBeUndefined();
  expect(quickStartCount(setupProgress(planDone), admin, false).left).toBe(0);
});

test('a step with nothing to do on this server is passed over', () => {
  expect(highlightedStep(setupProgress({ ...planDone, ai_drafts: 'unavailable' }), admin, false)).toBe('reply_targets');
});

test('a person whose roles cannot manage channels is highlighted the first step they may take', () => {
  expect(highlightedStep(setupProgress(), agent, false)).toBe('saved_replies');
});

test('before the steps are known nothing is highlighted', () => {
  expect(highlightedStep(undefined, admin, false)).toBeUndefined();
});

test('the step the sign-up goal recommends is highlighted while it is open: the import for a team leaving a helpdesk', () => {
  expect(highlightedStep(setupProgress({}, { recommended: 'import' }), admin, false)).toBe('import');
  expect(highlightedStep(setupProgress({ import: 'done' }, { recommended: 'import' }), admin, false)).toBe('email');
  // Inviting the team still starts with email.
  expect(highlightedStep(setupProgress({}, { recommended: 'invite' }), admin, false)).toBe('email');
});
