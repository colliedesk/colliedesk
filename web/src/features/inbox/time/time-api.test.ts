import { afterEach, expect, test, vi } from 'vitest';
import { PermissionError } from '../../../api/client';
import { timeApi } from './time-api';

afterEach(() => vi.unstubAllGlobals());

test('changing someone else’s entry is refused with the server’s own sentence', async () => {
  const message = 'Only its author or an admin changes this entry.';
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: { code: 'not_your_time_entry', message } }), { status: 403, headers: { 'Content-Type': 'application/json' } })));
  const refused = await timeApi.update('c', 'e', { minutes: 5 }).catch((error: unknown) => error);
  expect(refused).toBeInstanceOf(PermissionError);
  expect((refused as Error).message).toBe(message);
});
