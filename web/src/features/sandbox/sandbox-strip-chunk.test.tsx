import { screen } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { fetchMock, openApp, serve } from './sandbox-test-server';

// A tab opened before a deploy asks for a chunk that is gone.
vi.mock('./sandbox-strip', () => { throw new Error('gone'); });
vi.stubGlobal('fetch', fetchMock);
afterEach(() => { fetchMock.mockReset(); });

test('a strip that cannot load still says this is a sandbox', async () => {
  serve({ inside: true });
  openApp('/settings/account');
  await screen.findByRole('heading', { name: 'Account' });
  expect(await screen.findByText('Sandbox', { selector: '.plan-banner' })).toBeTruthy();
});
