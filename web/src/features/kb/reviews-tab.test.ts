import { expect, test } from 'vitest';
import { reviewsTabState } from './reviews-tab';

const pending = { decided: false };
const none = { decided: true, data: { reviews: [] } };
const two = { decided: true, data: { reviews: [{}, {}] } };
const failed = { decided: true };
const approving = { decided: true, data: { require_approval: true } };
const free = { decided: true, data: { require_approval: false } };
const on = { decided: true, data: { items: [{ require_approval: 'on' }] } };
const off = { decided: true, data: { items: [{ require_approval: 'inherit' }] } };

// The Reviews tab shows once, at its last place: "shown" waits for the count its badge carries and for the collections
// (the Articles tab's count comes with them and widens it), "hidden" for every answer.
test.each([
  ['the Reviews page itself is never waited for', true, pending, pending, pending, 'shown'],
  ['nothing answered yet', false, pending, pending, pending, 'pending'],
  ['texts wait for me', false, two, pending, off, 'shown'],
  ['texts wait for me, the collections (and the Articles count) not in yet', false, two, pending, pending, 'pending'],
  ['the help center asks approval, the count not in yet', false, pending, approving, off, 'pending'],
  ['a collection asks approval, the count not in yet', false, pending, free, on, 'pending'],
  ['the help center asks approval, none wait', false, none, approving, off, 'shown'],
  ['the help center asks approval, none wait, the collections not in yet', false, none, approving, pending, 'pending'],
  ['a collection asks approval, none wait', false, none, pending, on, 'shown'],
  ['none wait, the collections not in yet', false, none, free, pending, 'pending'],
  ['none wait, the help center not in yet', false, none, pending, off, 'pending'],
  ['nothing asks approval, none wait', false, none, free, off, 'hidden'],
  ['every question failed', false, failed, failed, failed, 'hidden'],
  ['the count failed, a collection asks approval', false, failed, free, on, 'shown'],
] as const)('%s', (_name, current, waiting, center, collections, state) => {
  expect(reviewsTabState(current, waiting, center, collections)).toBe(state);
});
