import { expect, test } from 'vitest';
import { nextAfter } from './resolve-toast-view';
import { fromLeft } from './use-list-keys';

test('fromLeft finds the row that took the place of one that left: its old neighbour on that side, else the next to the other one', () => {
  expect(fromLeft(['a', 'c'], { above: 'a', below: 'c' }, 1)).toBe(1);
  expect(fromLeft(['a', 'c'], { above: 'a', below: 'c' }, -1)).toBe(0);
  expect(fromLeft(['a', 'd'], { above: 'a', below: 'c' }, 1)).toBe(1);
  expect(fromLeft(['x', 'y'], { above: 'a', below: 'c' }, 1)).toBeUndefined();
});

const none = () => false;

test('the next conversation after a resolve is the row under it, else the one over it', () => {
  // Still listed (a view that keeps resolved ones): the row under it.
  expect(nextAfter(['a', 'b', 'c'], ['a', 'b', 'c'], 'b', none)).toBe('c');
  // It left the list: the row that was under it.
  expect(nextAfter(['a', 'b', 'c'], ['a', 'c'], 'b', none)).toBe('c');
  // The last row of the list: the one over it.
  expect(nextAfter(['a', 'b'], ['a'], 'b', none)).toBe('a');
  // Nothing left but itself.
  expect(nextAfter(['b'], [], 'b', none)).toBeUndefined();
  expect(nextAfter(['b'], ['b'], 'b', none)).toBeUndefined();
});

test('the last row of a page with more pages opens the row that moved up from the next page, not the one over it', () => {
  expect(nextAfter(['a', 'b'], ['a', 'n'], 'b', none)).toBe('n');
});

test('a conversation opened by a link and not in the list goes to the first row', () => {
  expect(nextAfter(['a', 'b'], ['a', 'b'], 'z', none)).toBe('a');
});

test('rows a teammate is writing a reply in are skipped, down first, then up', () => {
  const writing = (id: string) => id === 'c' || id === 'd';
  expect(nextAfter(['a', 'b', 'c', 'd', 'e'], ['a', 'c', 'd', 'e'], 'b', writing)).toBe('e');
  expect(nextAfter(['a', 'b', 'c', 'd'], ['a', 'c', 'd'], 'b', writing)).toBe('a');
  expect(nextAfter(['b', 'c'], ['c'], 'b', writing)).toBeUndefined();
});
