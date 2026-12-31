import { afterEach, expect, test, vi } from 'vitest';

afterEach(() => { vi.useRealTimers(); });

test('a test starts on the last day of 2026, whatever the machine says, and its clock runs', async () => {
  expect(new Date().getUTCFullYear()).toBe(2026);
  expect(new Date(Date.now()).toISOString()).toMatch(/^2026-12-31T1[2-9]/);
  const before = Date.now();
  await new Promise((resolve) => { setTimeout(resolve, 20); });
  expect(Date.now()).toBeGreaterThan(before);
  expect(new Date('2020-02-03T04:05:06Z').toISOString()).toBe('2020-02-03T04:05:06.000Z');
  expect(new Date()).toBeInstanceOf(Date);
});

test('a test that sets its own time has it', () => {
  vi.useFakeTimers({ now: new Date('2030-05-06T07:08:09Z') });
  expect(new Date().toISOString()).toBe('2030-05-06T07:08:09.000Z');
});

test('the day is back after a test that set its own', () => {
  expect(new Date().getUTCFullYear()).toBe(2026);
});
