import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { Me } from '../../api/schemas';
import { resetProductAnalyticsForTest } from '../../lib/product-analytics';
import { permissionsOf } from '../../test-roles';
import { paletteEntries } from '../shell/palette-entries';
import { fetchMock, openApp, serve } from './sandbox-test-server';

const posthog = vi.hoisted(() => ({ init: vi.fn(), identify: vi.fn(), register: vi.fn(), capture: vi.fn(), reset: vi.fn() }));
vi.mock('posthog-js/no-external', () => ({ default: posthog }));
vi.stubGlobal('fetch', fetchMock);
afterEach(() => { fetchMock.mockReset(); posthog.init.mockReset(); resetProductAnalyticsForTest(); });

const settled = () => new Promise((done) => setTimeout(done, 100));

// The config answers before the session does: analytics still waits to know whether this is a sandbox.
// The sandbox comes first, so a late start of the other case can never be counted here.
test('analytics never starts in a sandbox', async () => {
  serve({ inside: true, analytics: true, meDelay: 100 });
  openApp('/settings/account');
  await screen.findByRole('heading', { name: 'Account' });
  await settled();
  expect(posthog.init).not.toHaveBeenCalled();
});

test('analytics starts once in a workspace', async () => {
  serve({ inside: false, analytics: true, meDelay: 100 });
  openApp('/settings/account');
  await screen.findByRole('heading', { name: 'Account' });
  await waitFor(() => expect(posthog.init).toHaveBeenCalledTimes(1), { timeout: 4_000 });
});

test.each([[false, 1], [true, 0]])('Report a problem is left out of a sandbox (sandbox %s)', async (inside, offered) => {
  serve({ inside });
  openApp('/settings/account');
  await screen.findByRole('heading', { name: 'Account' });
  fireEvent.click(await screen.findByRole('button', { name: /^Account/ }));
  const menu = within(screen.getByRole('group', { name: 'Account' }));
  expect(menu.queryAllByRole('button', { name: 'Report a problem' })).toHaveLength(offered);
});

test.each([[false, true], [true, false]])('the palette offers no invite in a sandbox (sandbox %s)', (inside, offered) => {
  const me = { permissions: permissionsOf('admin'), workspace: { sandbox: inside }, agent: { roles: [] }, plan: null, token: null } as unknown as Me;
  expect(JSON.stringify(paletteEntries(me, {})).includes('"key":"invite"')).toBe(offered);
});
