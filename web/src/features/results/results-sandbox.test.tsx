import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { expect, test, vi } from 'vitest';
import { ResultsRoute } from './results-route';

const me = vi.hoisted(() => vi.fn());
vi.mock('../../api/client', async (actual) => {
  const client = await actual<typeof import('../../api/client')>();
  return { ...client, api: { ...client.api, me, billing: () => new Promise(() => {}), setupProgress: () => new Promise(() => {}) } };
});
vi.mock('../../api/results', () => ({ resultsApi: { get: () => new Promise(() => {}), report: () => new Promise(() => {}), shareLink: () => new Promise(() => {}), setWeekly: vi.fn() } }));
// The share link and the weekly email, and the sandbox's note in their place; the numbers are tested on their own.
vi.mock('./results-page', () => ({ ResultsPage: ({ admin }: { admin?: ReactNode }) => <main>{admin}</main> }));
vi.mock('./results-admin', () => ({ ResultsAdmin: () => <p>share link and weekly email</p> }));
vi.mock('../sandbox/sandbox', () => ({ SandboxNote: ({ page }: { page: string }) => <p>sandbox note: {page}</p> }));
vi.mock('@tanstack/react-router', () => ({ Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a> }));

test.each([[false, 'share link and weekly email'], [true, 'sandbox note: results']])('an admin of a sandbox gets the note in place of the share link (sandbox %s)', async (sandbox, shown) => {
  me.mockResolvedValue({ permissions: ['results:read', 'results:share'], timezone: 'UTC', workspace: { id: 'w1', timezone: 'UTC', sandbox }, plan: null });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><ResultsRoute onWindow={() => {}} onTeam={() => {}} onView={() => {}} /></QueryClientProvider>);
  expect(await screen.findByText(shown)).toBeTruthy();
  expect(screen.queryAllByText(/share link and weekly email|sandbox note/)).toHaveLength(1);
});
