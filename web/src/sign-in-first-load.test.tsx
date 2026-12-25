import { QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider, createMemoryHistory, createRouter } from '@tanstack/react-router';
import { render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { routeTree } from './app';
import { createQueryClient } from './query-client';

// Opening the app on the sign-in page (the website's Start free trial): nothing is on screen to keep while its
// chunk loads, so the page holds the sign-in form's grey shape and names the wait, never a blank page.
vi.mock('./features/auth/sign-in-part', () => new Promise(() => {}));
vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(() => {})));

test('a first visit to the sign-in page shows its loading state until the chunk arrives', async () => {
  const queryClient = createQueryClient();
  const router = createRouter({ routeTree, history: createMemoryHistory({ initialEntries: ['/sign-in?intent=trial'] }), context: { queryClient } });
  render(<QueryClientProvider client={queryClient}><RouterProvider router={router} /></QueryClientProvider>);
  expect(await screen.findByRole('status')).toHaveTextContent('Loading sign in…');
  expect(document.querySelector('main.redeem-page')).toHaveAttribute('aria-busy', 'true');
});
