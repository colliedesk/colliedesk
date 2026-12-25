import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import type { ResultsHistory } from '../../../api/results-history';
import { historyFixture } from './history-fixtures';
import { HistoryView } from './history-view';

const mocks = vi.hoisted(() => ({ results: vi.fn(), request: vi.fn(), me: vi.fn(), billing: vi.fn(), founding: vi.fn(), setup: vi.fn(), imports: vi.fn(), history: vi.fn(), update: vi.fn() }));
vi.mock('../../../api/client', async (actual) => {
  const client = await actual<typeof import('../../../api/client')>();
  return { ...client, request: mocks.request, api: { ...client.api, me: mocks.me, billing: mocks.billing, foundingSlots: mocks.founding, setupProgress: mocks.setup } };
});
vi.mock('../../../api/imports', async (actual) => ({ ...(await actual<typeof import('../../../api/imports')>()), importsApi: { list: mocks.imports } }));
vi.mock('../../../api/results', () => ({ resultsApi: { get: mocks.results } }));
vi.mock('../../../api/results-history', async (actual) => ({ ...(await actual<typeof import('../../../api/results-history')>()), resultsHistoryApi: { get: mocks.history, update: mocks.update } }));
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, search, children, ...rest }: { to: string; search?: Record<string, string>; children: ReactNode }) =>
    <a {...rest} href={search ? `${to}?${new URLSearchParams(search)}` : to}>{children}</a>,
}));

const all = ['results:read', 'results:share', 'imports:run', 'ai_settings:update', 'kb_articles:read', 'team:read', 'help_center:read', 'channels:read', 'billing:manage', 'conversations:read'];
const me = (plan: string | null, permissions = all) => ({
  permissions, timezone: 'UTC', workspace: { id: 'w1', timezone: 'UTC' },
  plan: plan ? { plan, trial_ends_at: '2027-01-01T12:00:00Z', admins: ['Mai Tran'] } : null,
});
const sellable = ['solo_monthly', 'solo_yearly', 'small_monthly', 'small_yearly', 'team_monthly', 'team_yearly', 'team25_monthly', 'team25_yearly', 'founding'];
const billing = (checkout_plans = sellable) => ({
  plan: 'trial', checkout_plans, checkout_refusals: [], migration_requested_at: null, usage: { agents: 1, pending_invites: 0, storage_bytes: 4_509_715_661 },
});
const freshdesk = (agents: number) => ({ items: [{ kind: 'import', state: 'done', created_at: '2026-12-20T00:00:00Z', preview: { agents: Array.from({ length: agents }, () => ({ active: true })) } }] });

beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers({ shouldAdvanceTime: true });
  vi.setSystemTime(new Date('2026-12-23T12:00:00Z'));
  mocks.results.mockReturnValue(new Promise(() => {}));
  mocks.request.mockReturnValue(new Promise(() => {}));
  mocks.me.mockResolvedValue(me('trial'));
  mocks.billing.mockResolvedValue(billing());
  mocks.founding.mockResolvedValue({ slots: 10, taken: 7, open: true });
  mocks.setup.mockResolvedValue({ steps: [], answers: { renewal_month: '2027-03' } });
  mocks.imports.mockResolvedValue(freshdesk(7));
});
afterEach(() => vi.useRealTimers());

function Harness() {
  const history = useQuery({ queryKey: ['results-history'], queryFn: mocks.history });
  return <HistoryView history={history.data as ResultsHistory | undefined} failed={history.isError} onRetry={() => void history.refetch()} confirming={false} paid={false} onCheckAgain={() => {}} />;
}

function show(history = historyFixture()) {
  mocks.history.mockResolvedValue(history);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>);
}

const heading = (name: string | RegExp) => screen.findByRole('heading', { level: 2, name });
const conclusion = () => screen.getByRole('heading', { level: 2, name: /hours|history|minutes/i }).closest('section')!;
const snapshot = '11111111-1111-4111-8111-111111111111';

describe('the conclusion', () => {
  test('adds the parts up, and every count opens the tickets it counts', async () => {
    const { container } = show();
    await heading('About 15 hours a month off your team');
    const metrics = [...container.querySelectorAll('a[href*="result="]')].map((link) => [link.textContent, new URL(link.getAttribute('href')!, 'http://x').searchParams.get('result')]);
    const at = (metric: string) => `${snapshot}:history.${metric}`;
    expect(screen.getByText(/ask a question that already has an article, so no article hours are counted for them\./)).toBeVisible();
    expect(metrics).toEqual([
      ['120 tickets', at('article')], ['340 tickets', at('other')], ['40 tickets', at('timed')], ['30 tickets', at('uncovered')], ['18 tickets', at('still_asked')],
      ['240', at('repeat')], ['620', at('tickets')], ['18', at('still_asked')], ['122', at('close')], ['200', at('scored')], ['50', at('partly')], ['28', at('off')],
      ['42', at('question.44444444-4444-4444-8444-444444444444')],
    ]);
  });

  test('has no total without the minutes a reply takes, and saves a typed number', async () => {
    const full = historyFixture();
    show(historyFixture({
      minutes: { value: null, from: null, measured: null, sample: null }, hours_a_month: null,
      articles: { ...full.articles, hours_a_month: null }, drafts: { ...full.drafts, hours_a_month: null },
    }));
    await heading('Add your minutes per reply to see the hours');
    expect(within(conclusion()).getAllByText('No minutes yet')).toHaveLength(2);
    expect(within(conclusion()).queryByRole('rowheader', { name: 'Total' })).toBeNull();
    const field = screen.getByLabelText('Minutes your team spends on one reply');
    fireEvent.change(field, { target: { value: '0' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(screen.getByRole('alert')).toHaveTextContent('Enter minutes from 0.1 to 480.');
    expect(mocks.update).not.toHaveBeenCalled();
    mocks.update.mockResolvedValue(historyFixture({ minutes: { value: 7.5, from: 'typed', measured: null, sample: null } }));
    fireEvent.change(field, { target: { value: '7,5' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await vi.waitFor(() => expect(screen.getByRole('button', { name: 'Change' })).toHaveFocus());
    expect(mocks.update.mock.calls[0][0]).toEqual({ minutes_per_reply: 7.5 });
    expect(screen.getByText('Saved. About 15 hours a month.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remove' })).toBeVisible();
  });

  test('adding up to nothing is said as no hours yet, with the next step, never as about 0 hours', async () => {
    const full = historyFixture();
    show(historyFixture({ hours_a_month: 0, articles: { ...full.articles, hours_a_month: 0 }, drafts: { ...full.drafts, state: 'none', hours_a_month: null } }));
    await heading('No hours to count yet');
    const next = screen.getByText(/Draft articles for your repeat questions to see what they take off your team\./);
    expect(within(next).getByRole('link', { name: 'Open Knowledge gaps' })).toHaveAttribute('href', '/knowledge/gaps');
    expect(within(conclusion()).getByRole('link', { name: 'Run a backtest' })).toHaveAttribute('href', '/results/backtest');
    expect(screen.queryByText(/About 0 hours/)).toBeNull();
  });

  test('a part still being worked out shows its progress and no number', async () => {
    const full = historyFixture();
    show(historyFixture({
      state: 'computing', snapshot_id: null, window: null, hours_a_month: null, minutes: { value: null, from: null, measured: null, sample: null },
      articles: { state: 'computing', progress: { done: 320, total: 1284 }, tickets: null, tickets_a_month: null, hours_a_month: null, uncovered: null },
      drafts: { ...full.drafts, state: 'computing', progress: null, scored: null, close: null, partly: null, off: null, close_percent: null, tickets: null, tickets_a_month: null, hours_a_month: null },
      totals: { tickets: null, questions: null, repeat_tickets: null, drafts_ready: null, articles_still_asked: null, still_asked_tickets: null }, questions: [], questions_total: 0,
    }));
    await heading('Working out the hours a month off your team');
    expect(within(conclusion()).getAllByText('Not ready yet')).toHaveLength(2);
    expect(within(conclusion()).getByRole('progressbar', { name: 'Reading your tickets' })).toHaveAttribute('aria-valuenow', '320');
    expect(conclusion().textContent!.match(/\d[\d,.]*/g)).toEqual(['320', '1,284']);
    expect(conclusion().querySelector('a')).toBeNull();
    expect(screen.getByText('They show here once your tickets are read.')).toBeVisible();
  });
});

describe('keeping the workspace', () => {
  test.each([
    [3, sellable, 'Founding'],
    [12, sellable, 'Team 25'],
    // Founding taken: the smallest plan that holds the team.
    [3, sellable.filter((plan) => plan !== 'founding'), 'Small'],
  ])('a Freshdesk team of %i is offered %s', async (agents, plans, name) => {
    mocks.imports.mockResolvedValue(freshdesk(agents));
    mocks.billing.mockResolvedValue(billing(plans));
    show();
    fireEvent.click(await screen.findByRole('button', { name: 'Keep this workspace' }));
    const dialog = screen.getByRole('dialog', { name: 'Keep this workspace' });
    expect(within(dialog).getByRole('heading', { level: 3, name })).toBeVisible();
    expect(within(dialog).getByRole('button', { name: 'Continue to payment' })).toHaveFocus();
    expect(within(dialog).getByText(new RegExp(`Your files take 4.2 GiB. ${name} holds`))).toBeVisible();
  });

  test('without billing:manage it names who can, and reads no billing', async () => {
    mocks.me.mockResolvedValue(me('trial', ['results:read']));
    show();
    expect(await screen.findByText('Only admins can choose a plan. Ask Mai Tran.')).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Keep this workspace' })).toBeNull();
    expect(mocks.billing).not.toHaveBeenCalled();
  });
});

describe('after paying', () => {
  beforeEach(() => mocks.me.mockResolvedValue(me('team')));
  const withCancel = (renews_on: string | null, cancelled_at: string | null = null) => {
    const full = historyFixture();
    return historyFixture({ switch: { renews_on, cancelled_at, steps: full.switch.steps.map((step) => (step.key === 'cancel' ? { ...step, status: cancelled_at ? 'done' : 'todo' } : step)) } });
  };

  test('the renewal date is set and cleared, and the old help desk marked cancelled and back', async () => {
    show(withCancel(null));
    await heading('Switch from Freshdesk');
    expect(await screen.findByText('In setup you said it renews in March.')).toBeVisible();
    const field = screen.getByLabelText('Freshdesk renews on');
    fireEvent.change(field, { target: { value: '2026-12-01' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(screen.getByRole('alert')).toHaveTextContent('Pick today or a later day.');
    expect(mocks.update).not.toHaveBeenCalled();

    mocks.update.mockResolvedValue(withCancel('2027-02-14'));
    fireEvent.change(field, { target: { value: '2027-02-14' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('Renews Feb 14, 2027. We email you on Feb 7, 2027.')).toBeVisible();
    const cancelRow = screen.getByRole('heading', { level: 3, name: 'Cancel Freshdesk' }).closest('li')!;
    await vi.waitFor(() => expect(within(cancelRow).getByRole('button', { name: 'Change' })).toHaveFocus());
    expect(mocks.update.mock.lastCall![0]).toEqual({ old_desk_renews_on: '2027-02-14' });

    mocks.update.mockResolvedValue(withCancel(null));
    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    await vi.waitFor(() => expect(screen.getByLabelText('Freshdesk renews on')).toHaveFocus());
    expect(mocks.update.mock.lastCall![0]).toEqual({ old_desk_renews_on: null });

    mocks.update.mockResolvedValue(withCancel(null, '2026-12-23T12:00:00Z'));
    fireEvent.click(screen.getByRole('button', { name: 'I cancelled Freshdesk' }));
    expect(await screen.findByText('Marked as cancelled Dec 23.')).toBeVisible();
    const step = screen.getByRole('heading', { level: 3, name: /Done:.*Cancel Freshdesk/ }).closest('li')!;
    await vi.waitFor(() => expect(within(step).getByRole('button', { name: 'Undo' })).toHaveFocus());
    expect(mocks.update.mock.lastCall![0]).toEqual({ old_desk_cancelled: true });
    mocks.update.mockResolvedValue(withCancel(null));
    fireEvent.click(within(step).getByRole('button', { name: 'Undo' }));
    await vi.waitFor(() => expect(screen.getByRole('button', { name: 'I cancelled Freshdesk' })).toHaveFocus());
    expect(mocks.update.mock.lastCall![0]).toEqual({ old_desk_cancelled: false });
  });

  test('a step is skipped and brought back, and a save that fails says so on its row', async () => {
    const full = historyFixture();
    const skipped = historyFixture({ switch: { ...full.switch, steps: full.switch.steps.map((step) => (step.key === 'invite' ? { ...step, status: 'skipped', detail: 'skipped_by_team' } : step)) } });
    show();
    await heading('Switch from Freshdesk');
    expect(screen.getByText('1 of 6 done')).toBeVisible();
    const row = () => screen.getByRole('heading', { level: 3, name: /Invite your team/ }).closest('li')!;
    mocks.update.mockRejectedValueOnce(new Error('API 500'));
    fireEvent.click(within(row()).getByRole('button', { name: 'Skip' }));
    expect(await within(row()).findByRole('alert')).toHaveTextContent('Not saved. Try again.');
    mocks.update.mockResolvedValue(skipped);
    fireEvent.click(within(row()).getByRole('button', { name: 'Skip' }));
    await vi.waitFor(() => expect(within(row()).getByRole('button', { name: 'Undo' })).toHaveFocus());
    expect(mocks.update.mock.lastCall![0]).toEqual({ switch_step: { key: 'invite', skipped: true } });
    expect(screen.getByText('1 of 5 done')).toBeVisible();
  });

  test('a list that was done when the view opened is folded away', async () => {
    const full = historyFixture();
    show(historyFixture({ switch: { ...full.switch, steps: full.switch.steps.map((step) => ({ ...step, status: 'done' })) } }));
    await heading('You have switched from Freshdesk');
    expect(screen.getByText('Show the 6 steps')).toBeVisible();
    expect(screen.queryByText('6 of 6 done')).toBeNull();
    expect(screen.queryByRole('heading', { name: 'Where the numbers come from' })).toBeNull();
  });

  test('the estimate stays, said to be replaced, until the month holds a number', async () => {
    const line = { count: 0, result: 'r', hours: 0 };
    const measured = { drafts_sent_unchanged: line, auto_answered: line, requests_avoided: { count: 0, hours: 0, from: '2026-11-23T00:00:00Z', to: '2026-12-23T00:00:00Z' }, hours: 0 };
    show(historyFixture({ measured }));
    await heading('About 15 hours a month off your team');
    expect(screen.getByText('Measured numbers will replace this estimate.')).toBeVisible();
  });

  test('measured numbers take the estimate’s place', async () => {
    const measured = {
      drafts_sent_unchanged: { count: 96, result: `${snapshot}:30d.ai_sent_unchanged`, hours: 9.6 }, auto_answered: { count: 48, result: `${snapshot}:30d.ai_auto_sent`, hours: 9.6 },
      // As the server sends the last 30 days of a Ho Chi Minh workspace: midnight to midnight, the end not counted.
      requests_avoided: { count: 18, hours: 3.6, from: '2026-11-23T17:00:00Z', to: '2026-12-23T17:00:00Z' }, hours: 22.8,
    };
    mocks.me.mockResolvedValue({ ...me('founding'), workspace: { id: 'w1', timezone: 'Asia/Ho_Chi_Minh' } });
    show(historyFixture({ measured }));
    await heading('22.8 hours off your team in the last 30 days');
    // The workspace's days, the last one today's: the end of the range is not a day of it.
    expect(screen.getByText('Measured in Colliedesk, Nov 24 – Dec 23')).toBeVisible();
    expect(screen.getByRole('link', { name: '96 conversations' })).toHaveAttribute('href', `/?status=all&result=${encodeURIComponent(`${snapshot}:30d.ai_sent_unchanged`)}`);
    expect(screen.queryByText('Measured numbers will replace this estimate.')).toBeNull();
  });
});

test('an article written after its tickets is published, not still asked, and opens', async () => {
  const full = historyFixture();
  const article = { id: '55555555-5555-4555-8555-555555555555', status: 'published' as const };
  show(historyFixture({ questions: [{ ...full.questions[0]!, state: 'published', article: { ...article, title: 'Refunds' } }] }));
  const table = await screen.findByRole('table', { name: 'Questions your customers keep asking' });
  expect(within(table).getByText('Published')).toBeVisible();
  expect(within(table).queryByText('Article exists, still asked')).toBeNull();
  expect(within(table).getByRole('link', { name: /^Open/ })).toHaveAttribute('href', `/knowledge/articles/${article.id}`);
});

test.each<[ResultsHistory['state'], string, string]>([
  ['none', 'Nothing from Freshdesk yet', 'Import from Freshdesk'], ['failed', 'The import failed, so nothing is added up', 'Open the import'],
])('a trial whose history is %s gets the one step', async (state, title, action) => {
  show(historyFixture({ state }));
  await heading(title);
  expect(screen.getByRole('link', { name: action })).toHaveAttribute('href', '/settings/data');
  expect(screen.queryByRole('button', { name: 'Keep this workspace' })).toBeNull();
});

describe('what is never offered or claimed', () => {
  const buy = () => screen.queryByRole('button', { name: 'Keep this workspace' });

  test('a self-hosted server has the list and no word about money', async () => {
    mocks.me.mockResolvedValue(me(null));
    show();
    await heading('Switch from Freshdesk');
    expect(buy()).toBeNull();
    expect(screen.queryByRole('link', { name: 'See all plans' })).toBeNull();
    expect(screen.queryByText(/trial|per month|billing/i)).toBeNull();
    expect(mocks.billing).not.toHaveBeenCalled();
  });

  test('under 30 days there is no monthly number and no total', async () => {
    const full = historyFixture();
    show(historyFixture({
      window: { from: '2026-10-11T09:00:00Z', to: '2026-10-23T09:00:00Z', days: 12 }, hours_a_month: null,
      articles: { ...full.articles, tickets_a_month: null, hours_a_month: null }, drafts: { ...full.drafts, tickets_a_month: null, hours_a_month: null },
    }));
    const card = (await heading('A monthly number needs 30 days of tickets')).closest('section')!;
    expect(within(card).getAllByText('No monthly number')).toHaveLength(2);
    expect(within(card).queryByRole('rowheader', { name: 'Total' })).toBeNull();
  });

  test('a plan the server refuses, or a team too large for every plan, gets no buy button', async () => {
    mocks.billing.mockResolvedValue({ ...billing(), checkout_refusals: sellable.map((plan) => ({ plan, reason: 'too_many_agents' })) });
    const refused = show();
    expect(await screen.findByRole('link', { name: 'See all plans' })).toBeVisible();
    expect(buy()).toBeNull();
    refused.unmount();
    mocks.billing.mockResolvedValue(billing(['founding']));
    mocks.imports.mockResolvedValue(freshdesk(12));
    const greyed = show();
    await heading('Founding');
    expect(buy()).toBeNull();
    greyed.unmount();
    mocks.billing.mockResolvedValue(billing());
    mocks.imports.mockResolvedValue(freshdesk(30));
    show();
    await heading('More than 25 agents');
    expect(buy()).toBeNull();
  });

  test('without results:share no step is skipped or brought back', async () => {
    mocks.me.mockResolvedValue(me('team', all.filter((permission) => permission !== 'results:share')));
    show();
    await heading('Switch from Freshdesk');
    expect(screen.queryByRole('button', { name: /^(Skip|Undo)$/ })).toBeNull();
  });

  test('a renewal date that passed asks for the next one', async () => {
    mocks.me.mockResolvedValue(me('team'));
    const full = historyFixture();
    show(historyFixture({ switch: { ...full.switch, renews_on: '2026-12-01' } }));
    expect(await screen.findByText(/Set the next date\./)).toBeVisible();
    expect(screen.getByLabelText('Freshdesk renews on')).toHaveValue('');
  });

  test('without the knowledge base the questions are counted, not shown', async () => {
    mocks.me.mockResolvedValue(me('trial', all.filter((permission) => permission !== 'kb_articles:read')));
    show();
    expect(await screen.findByText('12 questions. Reading them needs access to the knowledge base.')).toBeVisible();
    expect(screen.queryByText('How do I reset my password?')).toBeNull();
  });

  test('a checkout that is opening keeps the focus and is not sent twice; a failed one leaves the button working', async () => {
    let fail = (_: Error) => {};
    mocks.request.mockReturnValue(new Promise((_, reject) => { fail = reject; }));
    show();
    fireEvent.click(await screen.findByRole('button', { name: 'Keep this workspace' }));
    const pay = screen.getByRole('button', { name: 'Continue to payment' });
    fireEvent.click(pay);
    await vi.waitFor(() => expect(pay).toHaveAttribute('aria-disabled', 'true'));
    expect(pay).toBeEnabled();
    fireEvent.click(pay);
    // A second mutation would reach the request a few ticks later.
    await act(() => vi.advanceTimersByTimeAsync(50));
    expect(mocks.request).toHaveBeenCalledTimes(1);
    fail(new Error('API 500'));
    await vi.waitFor(() => expect(pay).toHaveTextContent('Try again'));
    expect(pay).toHaveFocus();
  });

  test('numbers from the old help desk that do not load say so and can be asked again', async () => {
    mocks.results.mockRejectedValue(new Error('API 500'));
    show();
    expect(await screen.findByText('Your Freshdesk numbers did not load.')).toBeVisible();
    fireEvent.click(within(screen.getByRole('region', { name: 'Your team in Freshdesk' })).getByRole('button', { name: 'Try again' }));
    await vi.waitFor(() => expect(mocks.results).toHaveBeenCalledTimes(2));
  });

  test('email that works while the import still syncs points at Data', async () => {
    mocks.me.mockResolvedValue(me('team'));
    const full = historyFixture();
    show(historyFixture({ switch: { ...full.switch, steps: full.switch.steps.map((step) => (step.key === 'email' ? { ...step, url: '/settings/data' } : step)) } }));
    const row = (await screen.findByRole('heading', { name: 'Forward your support email' })).closest('li')!;
    expect(within(row).getByRole('link', { name: 'Open Data' })).toHaveAttribute('href', '/settings/data');
    expect(within(row).getByText('Your email arrives here. One last import from Freshdesk is left.')).toBeVisible();
  });
});
