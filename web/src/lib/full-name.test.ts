import { expect, test } from 'vitest';
import { fullName } from './full-name';

test('a full name is the first and last name, trimmed; without a first name there is none', () => {
  expect(fullName(' Sam ', ' Okafor ')).toBe('Sam Okafor');
  expect(fullName('Sam', ' ')).toBe('Sam');
  expect(fullName(' ', 'Okafor')).toBe('');
});

test('first and last name that do not fit a display name together start it as the first name alone', () => {
  expect(fullName('S'.repeat(40), 'O'.repeat(39))).toBe(`${'S'.repeat(40)} ${'O'.repeat(39)}`);
  expect(fullName('S'.repeat(40), 'O'.repeat(40))).toBe('S'.repeat(40));
});
