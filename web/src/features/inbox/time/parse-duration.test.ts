import { expect, test } from 'vitest';
import { formatMinutes } from '../../../lib/format-minutes';
import { parseDuration } from './parse-duration';

test.each([
  ['30', 30], ['90', 90], ['30m', 30], ['45 min', 45], ['90m', 90], ['1h', 60], ['2 h', 120], ['1 hr', 60], ['2 hrs', 120], ['1h30', 90], ['1h30m', 90],
  ['1h 30m', 90], [' 1H 30 ', 90], ['1 h 45 min', 105], ['1:30', 90], ['0:05', 5], ['1.5h', 90], ['1,5 h', 90],
  ['.5h', 30], ['1.33h', 80],
])('reads %j as %i minutes', (text, minutes) => {
  expect(parseDuration(text)).toBe(minutes);
});

test.each(['', '   ', 'soon', 'h', '1h60', '1:60', '1:5', '1.5', '1,5', '1.5:00', '-30', '30s', '1h 30h', '1d'])('cannot read %j', (text) => {
  expect(parseDuration(text)).toBeNull();
});

test('reads back what the screen shows', () => {
  for (const minutes of [1, 30, 60, 105, 1440]) expect(parseDuration(formatMinutes(minutes))).toBe(minutes);
});
