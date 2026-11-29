import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider, createMemoryHistory, createRouter } from '@tanstack/react-router';
import { cleanup, render, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { routeTree } from './app';
import { createQueryClient } from './query-client';

// The sign-in page is its own chunk (sign-in-chunk.test.ts). Its route's loader asks for what the page reads, the
// server's config and a link's preview, with the chunk and not after it, so a slow network pays the chunk's round
// trip once (docs/internals/performance.md). The page is a stand-in here: every request below is the loader's.
vi.mock('./features/auth/sign-in-part', () => ({ RedeemRoute: () => <main>Sign-in page</main>, HandoffSignIn: () => <main>Hand-off</main> }));
const fetchMock = vi.fn((_url: string) => Promise.resolve(new Response('{}', { status: 404 })));
vi.stubGlobal('fetch', fetchMock);
afterEach(() => { cleanup(); fetchMock.mockClear(); });

const open = (path: string) => {
  const queryClient = createQueryClient();
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: [path] }), context: { queryClient } });
  return render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>);
};
const asked = () => fetchMock.mock.calls.map(([url]) => String(url));

test('opening a link asks for the config and the link’s preview from the route, with the chunk', async () => {
  const { findByText } = open('/sign-in?token=abc');
  await waitFor(() => expect(asked()).toContain('/api/v1/auth/invite-preview?token=abc'));
  expect(asked()).toContain('/api/v1/config');
  expect(await findByText('Sign-in page')).toBeInTheDocument();
});

test('a hand-off asks for no preview, and a sign-in without a link only for the config', async () => {
  const handoff = open('/sign-in?token=abc#handoff=one-time');
  await waitFor(() => expect(asked()).toContain('/api/v1/config'));
  expect(await handoff.findByText('Hand-off')).toBeInTheDocument();
  expect(asked().some((url) => url.startsWith('/api/v1/auth/invite-preview'))).toBe(false);
  cleanup();
  fetchMock.mockClear();
  open('/sign-in');
  await waitFor(() => expect(asked()).toContain('/api/v1/config'));
  expect(asked().some((url) => url.startsWith('/api/v1/auth/invite-preview'))).toBe(false);
});
