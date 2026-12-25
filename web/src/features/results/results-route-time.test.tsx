import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { expect, test, vi } from 'vitest';
import { ResultsRoute } from './results-route';

// Who sees the time card: the page draws what the route hands it, and the card itself has its own tests.
const me = vi.hoisted(() => vi.fn());
vi.mock('../../api/client', async (original) => ({ ...await original<typeof import('../../api/client')>(), api: { me } }));
vi.mock('./results-page', () => ({ ResultsPage: ({ team }: { team?: ReactNode }) => <main>{team}</main> }));
vi.mock('./results-team', () => ({ ResultsTeam: () => <h2>Team report</h2> }));
vi.mock('./results-time', () => ({ ResultsTime: () => <h2>Time by company</h2> }));

test.each([
  [['results:read'], false],
  [['results:read', 'conversations:read'], true],
])('with %j the time card shows: %s', async (permissions, shown) => {
  me.mockResolvedValue({ permissions, timezone: 'UTC', workspace: { id: 'w1', timezone: 'UTC' }, plan: null });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <ResultsRoute view="numbers" onWindow={() => {}} onTeam={() => {}} onView={() => {}} /></QueryClientProvider>);
  // The session has arrived once the query has answered.
  await vi.waitFor(() => expect(me).toHaveBeenCalled());
  if (shown) expect(await screen.findByRole('heading', { name: 'Time by company' })).toBeInTheDocument();
  else {
    await new Promise((done) => setTimeout(done, 50));
    expect(screen.getByRole('heading', { name: 'Team report' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Time by company' })).toBeNull();
  }
});
