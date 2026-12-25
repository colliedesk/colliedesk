import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { useState } from 'react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import type { ResultsHistory } from '../../api/results-history';
import { historyFixture } from './history/history-fixtures';
import { historyPart } from './history/history-part';
import { ResultsRoute } from './results-route';

const mocks = vi.hoisted(() => ({ me: vi.fn(), billing: vi.fn(), history: vi.fn(), results: vi.fn(), report: vi.fn(), imports: vi.fn() }));
vi.mock('../../api/client', async (actual) => {
  const client = await actual<typeof import('../../api/client')>();
  return { ...client, api: { ...client.api, me: mocks.me, billing: mocks.billing, foundingSlots: () => new Promise(() => {}), setupProgress: () => new Promise(() => {}) } };
});
vi.mock('../../api/imports', async (actual) => ({ ...(await actual<typeof import('../../api/imports')>()), importsApi: { list: mocks.imports } }));
vi.mock('../../api/results-history', async (actual) => ({ ...(await actual<typeof import('../../api/results-history')>()), resultsHistoryApi: { get: mocks.history } }));
// The numbers page is tested on its own; here only which view shows matters.
vi.mock('./results-page', () => ({ ResultsPage: ({ tabs }: { tabs?: ReactNode }) => <main>{tabs}<h1>The numbers</h1></main> }));
vi.mock('../../api/results', () => ({ resultsApi: { get: mocks.results, report: mocks.report, shareLink: () => new Promise(() => {}), setWeekly: vi.fn() } }));
vi.mock('../backtest/backtest-entry', () => ({ BacktestResultsCard: () => null }));
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, search, children, ...rest }: { to: string; search?: Record<string, string>; children: ReactNode }) =>
    <a {...rest} href={`${to}?${new URLSearchParams(search)}`}>{children}</a>,
}));

const me = (plan: string | null) => ({
  permissions: ['results:read', 'billing:manage'], timezone: 'UTC', workspace: { id: 'w1', timezone: 'UTC' },
  plan: plan ? { plan, admins: [] } : null,
});

beforeEach(async () => {
  vi.clearAllMocks();
  await historyPart.ready();
  mocks.history.mockResolvedValue(historyFixture());
  for (const pending of [mocks.results, mocks.report, mocks.imports]) pending.mockReturnValue(new Promise(() => {}));
  sessionStorage.clear();
  localStorage.clear();
});
afterEach(() => { vi.useRealTimers(); window.location.hash = ''; });

interface Shown { view?: 'history' | 'numbers'; checkoutReturned?: boolean; window?: '30d' | '7d'; team?: { days?: '7d'; from?: string; to?: string }; onView?: (view: 'history' | 'numbers') => void }

function show({ onView = () => {}, ...props }: Shown = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}><ResultsRoute onWindow={() => {}} onTeam={() => {}} onView={onView} {...props} /></QueryClientProvider>);
}

// The route as app.tsx drives it: changing the tab drops checkout from the address.
function Routed(start: Pick<Shown, 'view' | 'checkoutReturned'>) {
  const [address, setAddress] = useState(start);
  return <ResultsRoute onWindow={() => {}} onTeam={() => {}} {...address} onView={(view) => setAddress({ view })} />;
}
const showRouted = (start: Pick<Shown, 'view' | 'checkoutReturned'>) =>
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Routed {...start} /></QueryClientProvider>);

const tabs = () => screen.queryByRole('tablist', { name: 'Reports' });
const tab = (name: string) => within(screen.getByRole('tablist', { name: 'Reports' })).getByRole('tab', { name });
const historyHeading = () => screen.findByRole('tabpanel', { name: 'In your history' });
const numbersHeading = () => screen.findByRole('heading', { name: 'The numbers' });

test('a trial with an imported history opens on it', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  show();
  await historyHeading();
  expect(tab('In your history')).toHaveAttribute('aria-selected', 'true');
  expect(tab('Before and after')).toHaveAttribute('aria-selected', 'false');
  expect(await screen.findByRole('heading', { level: 2, name: 'About 15 hours a month off your team' })).toBeVisible();
  expect(screen.getByRole('heading', { level: 1, name: 'Reports' })).toBeVisible();
});

test('the other tab asks for the numbers', async () => {
  const onView = vi.fn();
  mocks.me.mockResolvedValue(me('trial'));
  show({ onView });
  await historyHeading();
  fireEvent.click(tab('Before and after'));
  expect(onView).toHaveBeenCalledWith('numbers');
});

test('a trial with no finished import opens on the numbers, with no second view to offer', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  mocks.history.mockResolvedValue(historyFixture({ state: 'none' }));
  show();
  await numbersHeading();
  expect(tabs()).toBeNull();
});

test('a trial with a failed import opens on the numbers and can read why in the history', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  mocks.history.mockResolvedValue(historyFixture({ state: 'failed' }));
  show();
  await numbersHeading();
  expect(tab('Before and after')).toHaveAttribute('aria-selected', 'true');
});

test('a trial whose history cannot be read opens on the numbers', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  mocks.history.mockRejectedValue(new Error('API 500'));
  show();
  await numbersHeading();
  expect(tabs()).toBeNull();
});

test('a paid workspace opens on the numbers, with a tab to its history', async () => {
  mocks.me.mockResolvedValue(me('founding'));
  show();
  await numbersHeading();
  await vi.waitFor(() => expect(tab('In your history')).toHaveAttribute('aria-selected', 'false'));
});

test('the view in the address wins over the default', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  const numbers = show({ view: 'numbers' });
  await numbersHeading();
  numbers.unmount();
  mocks.me.mockResolvedValue(me(null));
  show({ view: 'history' });
  await historyHeading();
});

test('a part still being worked out is read again every 3 seconds, until it is done', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  mocks.me.mockResolvedValue(me('trial'));
  mocks.history.mockResolvedValueOnce(historyFixture({ state: 'computing' })).mockResolvedValue(historyFixture());
  show({ view: 'history' });
  await historyHeading();
  await vi.waitFor(() => expect(mocks.history).toHaveBeenCalledTimes(1));
  await act(() => vi.advanceTimersByTimeAsync(3_000));
  await vi.waitFor(() => expect(mocks.history).toHaveBeenCalledTimes(2));
  await act(() => vi.advanceTimersByTimeAsync(9_000));
  expect(mocks.history).toHaveBeenCalledTimes(2);
});

test('back from the checkout the payment is confirmed until the plan is there', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  // The session says trial until it is read again after the payment.
  mocks.me.mockResolvedValueOnce(me('trial')).mockResolvedValue(me('founding'));
  mocks.billing.mockResolvedValueOnce({ plan: 'trial' }).mockResolvedValue({ plan: 'founding', migration_requested_at: null });
  show({ view: 'history', checkoutReturned: true });
  expect(await screen.findByRole('heading', { name: 'Confirming your payment' })).toBeVisible();
  await act(() => vi.advanceTimersByTimeAsync(2_000));
  await vi.waitFor(() => expect(screen.queryByRole('heading', { name: 'Confirming your payment' })).toBeNull());
  // The paid plan changes what the history shows: the notice, then the list of what is left, with the focus on it.
  expect(await screen.findByText('Payment confirmed. Welcome to Founding.')).toBeVisible();
  await vi.waitFor(() => expect(screen.getByRole('heading', { name: 'Switch from Freshdesk' })).toHaveFocus());
  expect(screen.queryByRole('button', { name: 'Keep this workspace' })).toBeNull();
});

test('an address that names a period or the weekly email is about the numbers, even for a trial', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  for (const address of [{ window: '7d' }, { team: { days: '7d' } }, { team: { from: '2026-12-01', to: '2026-12-10' } }] as const) {
    const page = show(address);
    await numbersHeading();
    page.unmount();
  }
  window.location.hash = '#weekly-email';
  show();
  await numbersHeading();
});

test('a view the address does not name is ignored', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  show({ view: 'zzz' as never });
  await historyHeading();
  expect(tab('In your history')).toHaveAttribute('aria-selected', 'true');
});

test('the view shown is remembered, so the inbox can come back to it', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  show();
  await historyHeading();
  await vi.waitFor(() => expect(sessionStorage.getItem('colliedesk.results-view')).toBe('history'));
});

test('a trial opening on the history does not read the reports', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  mocks.history.mockImplementation(() => new Promise((resolve) => setTimeout(() => resolve(historyFixture()), 50)));
  show();
  await historyHeading();
  expect(mocks.report).not.toHaveBeenCalled();
});

test('the numbers of a paid workspace do not poll the history', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  mocks.me.mockResolvedValue(me('team'));
  mocks.history.mockResolvedValue(historyFixture({ state: 'computing' }));
  show();
  await numbersHeading();
  await act(() => vi.advanceTimersByTimeAsync(10_000));
  expect(mocks.history).toHaveBeenCalledTimes(1);
});

test('a confirmation that arrived before the browser came back is still said', async () => {
  mocks.me.mockResolvedValue(me('founding'));
  mocks.billing.mockResolvedValue({ plan: 'founding', migration_requested_at: null });
  showRouted({ view: 'history', checkoutReturned: true });
  expect(await screen.findByText('Payment confirmed. Welcome to Founding.')).toBeVisible();
});

test('changing the tab while the payment is confirmed never offers to buy again', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  mocks.billing.mockResolvedValue({ plan: 'trial' });
  showRouted({ view: 'history', checkoutReturned: true });
  await screen.findByRole('heading', { name: 'Confirming your payment' });
  fireEvent.click(tab('Before and after'));
  await numbersHeading();
  fireEvent.click(tab('In your history'));
  expect(await screen.findByRole('heading', { name: 'Confirming your payment' })).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Keep this workspace' })).toBeNull();
});

test('going back to 30 days on the numbers does not move a trial to the other view', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const page = (days: '30d' | '7d') => <QueryClientProvider client={client}><ResultsRoute window={days} onWindow={() => {}} onTeam={() => {}} onView={() => {}} /></QueryClientProvider>;
  const { rerender } = render(page('7d'));
  await numbersHeading();
  rerender(page('30d'));
  await numbersHeading();
  expect(screen.queryByRole('tabpanel', { name: 'In your history' })).toBeNull();
});

// The two views are two pages: the tab list is drawn anew, and the focus must not fall to the page.
test('the chosen tab keeps the focus, by arrow key or by click', async () => {
  mocks.me.mockResolvedValue(me('trial'));
  showRouted({});
  await historyHeading();
  tab('In your history').focus();
  fireEvent.keyDown(tab('In your history'), { key: 'ArrowRight' });
  await numbersHeading();
  expect(tab('Before and after')).toHaveFocus();
  fireEvent.keyDown(tab('Before and after'), { key: 'ArrowLeft' });
  await historyHeading();
  expect(tab('In your history')).toHaveFocus();
  fireEvent.click(tab('Before and after'));
  await numbersHeading();
  expect(tab('Before and after')).toHaveFocus();
});

describe('the wait for the payment outlives the page', () => {
  const mark = 'colliedesk.checkout-wait.w1';
  const confirming = () => screen.findByRole('heading', { name: 'Confirming your payment' });
  const buy = () => screen.findByRole('button', { name: 'Keep this workspace' });
  const trialOnSale = () => {
    mocks.me.mockResolvedValue({ ...me('trial'), plan: { plan: 'trial', admins: [], trial_ends_at: '2027-01-05T00:00:00Z' } });
    mocks.billing.mockResolvedValue({ plan: 'trial', checkout_plans: ['founding'], checkout_refusals: [], usage: { agents: 1, pending_invites: 0, storage_bytes: 1 } });
    mocks.imports.mockResolvedValue({ items: [] });
  };

  test('opened again without checkout in the address, here or in another tab, it still waits', async () => {
    trialOnSale();
    const returned = show({ view: 'history', checkoutReturned: true });
    await confirming();
    returned.unmount();
    show({ view: 'history' });
    expect(await confirming()).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Keep this workspace' })).toBeNull();
  });

  test('it gives up after an hour, so the plan can be bought again', async () => {
    trialOnSale();
    localStorage.setItem(mark, String(Date.now() - 61 * 60_000));
    show({ view: 'history' });
    expect(await buy()).toBeVisible();
  });

  test('another workspace’s wait is not this one’s', async () => {
    trialOnSale();
    localStorage.setItem('colliedesk.checkout-wait.w2', String(Date.now()));
    show({ view: 'history' });
    expect(await buy()).toBeVisible();
  });

  test('a tab already open stops selling when another tab comes back from the checkout', async () => {
    trialOnSale();
    show({ view: 'history' });
    await buy();
    localStorage.setItem(mark, String(Date.now()));
    fireEvent(window, new StorageEvent('storage'));
    expect(await confirming()).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Keep this workspace' })).toBeNull();
  });

  test('a checkout that was not paid for writes nothing', async () => {
    trialOnSale();
    show({ view: 'history' });
    await buy();
    expect(localStorage.getItem(mark)).toBeNull();
  });

  test('a browser that refuses storage sells as before', async () => {
    trialOnSale();
    const refused = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('SecurityError'); });
    show({ view: 'history' });
    expect(await buy()).toBeVisible();
    refused.mockRestore();
  });

  test('once the plan is there the mark goes, and the next visit says nothing about it', async () => {
    mocks.me.mockResolvedValue(me('founding'));
    mocks.billing.mockResolvedValue({ plan: 'founding', migration_requested_at: null });
    localStorage.setItem(mark, String(Date.now()));
    const first = show({ view: 'history' });
    expect(await screen.findByText('Payment confirmed. Welcome to Founding.')).toBeVisible();
    expect(localStorage.getItem(mark)).toBeNull();
    first.unmount();
    show({ view: 'history' });
    await screen.findByRole('heading', { name: 'Switch from Freshdesk' });
    expect(screen.queryByText(/Payment confirmed/)).toBeNull();
  });
});
