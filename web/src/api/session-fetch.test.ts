import { afterEach, expect, test, vi } from 'vitest';
import { navigation } from '../lib/stale-build';
import { api, requestNoContent } from './client';

const fetchMock = vi.fn();
vi.stubGlobal('fetch', fetchMock);
afterEach(() => { fetchMock.mockReset(); vi.restoreAllMocks(); });

const workspaceID = '22222222-2222-4222-8222-222222222222';
const me = { agent: { id: '11111111-1111-4111-8111-111111111111', email: 'sam@example.com', display_name: 'Sam', roles: [], timezone_override: null, public_name: null },
  workspace: { id: workspaceID, slug: 'beta', name: 'Beta Desk', timezone: 'UTC', sandbox: false }, timezone: 'UTC', token: null, permissions: [], plan: null };
const json = (status: number, body: unknown) => new Response(status === 204 ? null : JSON.stringify(body), { status });
const named = (call: number) => (fetchMock.mock.calls[call][1] as { headers?: Record<string, string> }).headers?.['X-Workspace-Id'];
const signedIn = async () => { fetchMock.mockResolvedValueOnce(json(200, me)); await api.me(); fetchMock.mockClear(); };

test('once the session is known, every request names its workspace', async () => {
  fetchMock.mockResolvedValueOnce(json(200, me));
  await api.me();
  expect(named(0)).toBeUndefined();
  fetchMock.mockResolvedValueOnce(json(204, null));
  await requestNoContent('/api/v1/conversations/1', { method: 'DELETE' });
  expect(named(1)).toBe(workspaceID);
});

test.each([
  ['signing out', () => api.logout()],
  ['opening a sign-in link', () => api.redeem('link', 'Firefox')],
])('%s names no workspace, so the old one cannot refuse it', async (_, call) => {
  await signedIn();
  fetchMock.mockResolvedValueOnce(json(204, null));
  await call().catch(() => {});
  expect(named(0)).toBeUndefined();
});

test('a request refused because the session moved loads the page again, once', async () => {
  const reload = vi.spyOn(navigation, 'reload').mockImplementation(() => {});
  await signedIn();
  fetchMock.mockImplementation(() => Promise.resolve(json(409, { error: { code: 'workspace_changed', message: 'Another workspace.' } })));
  await Promise.allSettled([requestNoContent('/api/v1/a', { method: 'POST' }), requestNoContent('/api/v1/b', { method: 'POST' })]);
  expect(reload).toHaveBeenCalledTimes(1);
  expect(fetchMock).toHaveBeenCalledTimes(2);
});

test('another refusal is left to the page', async () => {
  const reload = vi.spyOn(navigation, 'reload').mockImplementation(() => {});
  await signedIn();
  fetchMock.mockResolvedValueOnce(json(409, { error: { code: 'config_changed', message: 'Changed.' } }));
  await requestNoContent('/api/v1/a', { method: 'POST' }).catch(() => {});
  expect(reload).not.toHaveBeenCalled();
});
