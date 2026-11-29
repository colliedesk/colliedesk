import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider, createMemoryHistory, createRouter } from '@tanstack/react-router';
import { render, screen, waitFor } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { routeTree } from './app';
import { createQueryClient } from './query-client';

// The sign-in route's loader asks for a link's preview with the page's chunk (sign-in-loader.test.tsx). A pairing link
// has no preview (401): the page then shows the link page, and must not ask again when it mounts.
const fetchMock = vi.fn((url: string) => Promise.resolve(url.startsWith('/api/v1/auth/invite-preview')
  ? new Response(JSON.stringify({ error: { code: 'unauthorized', message: 'no' } }), { status: 401 })
  : new Response(JSON.stringify({ cloud_sign_in: { enabled: false, publishable_key: null }, billing: { enabled: false }, signup: { enabled: false },
    limits: { outgoing_attachments_bytes: 1, outgoing_attachments_files: 1 }, product_analytics: { enabled: false, key: null, host: null, realm: null }, ai: { server_provider: false } }), { status: 200 })));
vi.stubGlobal('fetch', fetchMock);

test('a pairing link asks for its preview once, though the route asked before the page mounted', async () => {
  const queryClient = createQueryClient();
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: ['/sign-in?token=pairing-token'] }), context: { queryClient } });
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>);
  expect(await screen.findByRole('button', { name: 'Continue to Colliedesk' })).toBeInTheDocument();
  await new Promise((resolve) => { setTimeout(resolve, 100); });
  await waitFor(() => expect(fetchMock.mock.calls.filter(([url]) => String(url).startsWith('/api/v1/auth/invite-preview'))).toHaveLength(1));
});
