import { fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { backtestSchema, backtestsApi, estimateSchema } from '../../api/backtests';
import type { Backtest, BacktestSorting } from '../../api/backtests';
import { BacktestReport } from './backtest-report';
import type { BacktestReportProps } from './backtest-report';
import { BacktestDialog } from './backtest-dialog';

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const model = { source: 'server' as const, provider_id: null, provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5' };
const sorting = (over: Partial<BacktestSorting> = {}): BacktestSorting => ({
  state: 'done', sort_size: 150, sorted: 140, failed: 10, automated: 35, marked_spam: 6, removed: 0, cost_micro_usd: 40_000,
  needs: { code_change: 20, lookup: 30, knowledge: 50, operation: 5 },
  types: { labelled: 80, matched: 60, by_type: [{ type: 'Billing question', labelled: 40, matched: 32 }, { type: 'Bug', labelled: 37, matched: 26 }, { type: 'How-to', labelled: 3, matched: 2 }] },
  from_run: null, ...over,
});
function run(overrides: Partial<Backtest> = {}): Backtest {
  return backtestSchema.parse({
    id: id(1), state: 'finished', error_code: null, trigger: 'manual', knowledge: 'as_of_reply', purpose: 'backtest', requested_size: 200,
    counts: { sampled: 200, drafted: 200, scored: 200, failed: 0, pending: 0, removed: 0, sorted: 140, sort_size: 150, sort_pending: 0, no_procedure: 0, pick_failed: 0 },
    replies: { with_reply: 230, resolved: 240 }, kb_left_out: 0, draft: model, judge: model, grader_version: 'grade-1', estimate_micro_usd: 710_000,
    cost_micro_usd: 700_000, provider_cost: null, seconds_per_draft: 4, requested_by: null, stopped_by: { id: id(9), name: 'Mai' },
    created_at: '2026-11-29T02:12:00Z', started_at: '2026-11-29T02:12:00Z', finished_at: '2026-11-29T02:38:00Z',
    totals: { close: 82, partly: 72, off: 46 }, by_tag: [], by_cause: [],
    by_type: [{ type: 'Bug', replayed: 60, close: 30, partly: 20, off: 10 }, { type: null, replayed: 40, close: 10, partly: 20, off: 10 }],
    sorting: sorting(), group_id: id(1), group_position: 1, sample_of_run_id: null, procedures: [], by_procedure: [], procedure_sources_left_out: 0, group: [], before: null, ...overrides,
  });
}
const link = (children: ReactNode, className?: string) => <a href="#" className={className}>{children}</a>;
function report(overrides: Partial<BacktestReportProps> = {}) {
  const props: BacktestReportProps = {
    run: run(), runs: [run()], loading: false, failed: false, onRetry: () => {}, timezone: 'UTC',
    access: { isAdmin: true, readsRows: true, readsText: true, writesArticles: true }, filter: {}, onFilter: vi.fn(), rowsLoading: false, page: 1, onPage: () => {},
    links: { filter: (_f, children, className) => link(children, className), sorted: (_f, children, className) => link(children, className),
      conversation: (_c, children, className) => link(children, className), row: (_r, children, className) => link(children, className), run: () => {}, runLink: (_r: string, children: ReactNode) => link(children),
      writeArticle: <a href="#">Write an article</a>, addProvider: <a href="#">Add your own provider</a> },
    onRun: () => {}, onStop: () => {}, onDelete: () => {}, sortedFilter: {}, onSortedFilter: vi.fn(),
    sorted: { items: [
      { conversation_id: id(40), number: 901, subject: 'Invoice #4411 is ready', state: 'sorted', automated: true, need: null, type_expected: null, type_guess: null, reason: 'A billing notice.', error_code: null, text_cleared: false },
      { conversation_id: id(41), number: 902, subject: 'App crashes on save', state: 'sorted', automated: false, need: 'code_change', type_expected: 'Bug', type_guess: 'Bug', reason: 'A crash.', error_code: null, text_cleared: false },
      { conversation_id: id(42), number: 903, subject: 'Where is my refund', state: 'sorted', automated: false, need: 'lookup', type_expected: 'Billing question', type_guess: 'How-to', reason: null, error_code: null, text_cleared: true },
      { conversation_id: id(43), number: 904, subject: 'Login loop', state: 'queued', automated: null, need: null, type_expected: null, type_guess: null, reason: null, error_code: null, text_cleared: false },
    ], total: 4, next_before: null }, sortedLoading: false, ...overrides,
  };
  render(<BacktestReport {...props} />);
  return props;
}

afterEach(() => { vi.restoreAllMocks(); });

describe('what came in', () => {
  it('counts automated mail out of what was sorted, spam apart, and what the others needed by count', () => {
    report();
    const card = screen.getByRole('region', { name: 'What came in' });
    // 35 of 140 sorted (not of 150 asked): 25%.
    expect(within(card).getByText('Automated mail: 35 of 140 (25%)')).toBeInTheDocument();
    expect(within(card).getByRole('link', { name: '25%' })).toBeInTheDocument();
    expect(within(card).getByText('Plus 6 your team marked spam.')).toBeInTheDocument();
    expect(within(card).getByText('What the other 105 needed')).toBeInTheDocument();
    expect(within(card).getAllByRole('link').slice(1).map((item) => item.textContent)).toEqual(['Knowledge', 'Lookup', 'Code change', 'Operation']);
    expect(within(card).getByText('10 could not be sorted.')).toBeInTheDocument();
  });

  it('sorting by ticket types counts only tickets with a type, keeps the denominator on a phone, and folds small types', () => {
    report();
    const card = screen.getByRole('region', { name: 'Sorting by your ticket types' });
    expect(within(card).getByText('Sorting matched your types on 60 of 80 (75%)')).toBeInTheDocument();
    expect(within(card).getByText('32 of 40')).toBeInTheDocument();
    expect(within(card).queryByText('How-to')).not.toBeInTheDocument();
    fireEvent.click(within(card).getByRole('button', { name: 'Types under 5 tickets: 1 more' }));
    expect(within(card).getByText('How-to')).toBeInTheDocument();
    expect(within(card).getByRole('link', { name: '20 missed' })).toBeInTheDocument();
  });

  it('a workspace without ticket types is told there is nothing to compare with', () => {
    report({ run: run({ sorting: sorting({ types: null }) }) });
    const card = screen.getByRole('region', { name: 'Sorting by your ticket types' });
    expect(within(card).getByText('No ticket types to compare with')).toBeInTheDocument();
    expect(within(card).getByText('Types come from a Freshdesk import.')).toBeInTheDocument();
  });

  it('the sorted conversations say how each was sorted and whether its type matched, with a reason erased after 90 days', () => {
    report();
    const list = screen.getByRole('region', { name: 'Sorted conversations' });
    expect(within(list).getByRole('button', { name: 'All 150' })).toBeInTheDocument();
    expect(within(list).getByRole('button', { name: 'Automated 35' })).toBeInTheDocument();
    expect(within(list).getByRole('button', { name: 'For a person 105' })).toBeInTheDocument();
    expect(within(list).getByText('Not counted')).toBeInTheDocument();
    expect(within(list).getByText('matched')).toBeInTheDocument();
    expect(within(list).getByText('guessed How-to')).toBeInTheDocument();
    expect(within(list).getByText('#903 · Reason deleted after 90 days.')).toBeInTheDocument();
    expect(within(list).getByText('Not sorted yet')).toBeInTheDocument();
  });

  it('scores per ticket type sit beside By tag, untyped last', () => {
    report();
    const card = screen.getByRole('region', { name: 'By ticket type' });
    expect(within(card).getAllByRole('rowheader').map((cell) => cell.firstChild?.textContent)).toEqual(['Bug', 'No type']);
  });

  it('a run with too few replies puts the sorting by ticket types first, under why it could not replay', () => {
    report({ run: run({ state: 'not_enough_replies', error_code: 'not_enough_replies', counts: { sampled: 0, drafted: 0, scored: 0, failed: 0, pending: 0, removed: 0, sorted: 31, sort_size: 31, sort_pending: 0, no_procedure: 0, pick_failed: 0 },
      replies: { with_reply: 7, resolved: 31 }, totals: { close: 0, partly: 0, off: 0 }, sorting: sorting({ sort_size: 31, sorted: 31, failed: 0, automated: 10 }) }) });
    expect(screen.getByText('7 of 31 resolved conversations have an agent reply.')).toBeInTheDocument();
    expect(screen.getByText('A backtest needs at least 20. We sorted your inbox instead.')).toBeInTheDocument();
    const headings = screen.getAllByRole('heading', { level: 2 }).map((heading) => heading.textContent);
    expect(headings.indexOf('Sorting by your ticket types')).toBeLessThan(headings.indexOf('What came in'));
    expect(screen.queryByRole('region', { name: 'How close the drafts came' })).not.toBeInTheDocument();
  });

  it('while it sorts, the progress counts sorted conversations', () => {
    report({ run: run({ state: 'running', finished_at: null, counts: { sampled: 200, drafted: 0, scored: 0, failed: 0, pending: 200, removed: 0, sorted: 40, sort_size: 150, sort_pending: 110, no_procedure: 0, pick_failed: 0 },
      totals: { close: 0, partly: 0, off: 0 }, sorting: sorting({ state: 'running', sorted: 40, failed: 0 }) }) });
    expect(screen.getByRole('heading', { name: 'Sorting 40 of 150 conversations' })).toBeInTheDocument();
    expect(screen.getByText('Replaying starts after that. You can leave this page.')).toBeInTheDocument();
  });

  it('stopped while sorting says what was sorted and shows no score', () => {
    report({ run: run({ state: 'cancelled', error_code: 'cancelled', counts: { sampled: 200, drafted: 0, scored: 0, failed: 0, pending: 200, removed: 0, sorted: 12, sort_size: 150, sort_pending: 138, no_procedure: 0, pick_failed: 0 },
      totals: { close: 0, partly: 0, off: 0 }, sorting: sorting({ state: 'failed', sorted: 12, failed: 0, automated: 3 }) }) });
    expect(screen.getByText('Stopped by Mai while sorting, at 12 of 150 sorted.').parentElement).toHaveTextContent('Nothing was replayed. The sorting numbers count those 12.');
    expect(screen.queryByRole('region', { name: 'How close the drafts came' })).not.toBeInTheDocument();
    expect(screen.getByText('Not sorted: the run stopped')).toBeInTheDocument();
  });
});

describe('the dialog with too few replies', () => {
  it('sorts only: no knowledge to pick, "Sorted by", and the button says how many it sorts', async () => {
    const server = { ...model, calls: 31, micro_usd: 5_000 };
    vi.spyOn(backtestsApi, 'estimate').mockResolvedValue(estimateSchema.parse({
      knowledge: 'as_of_reply', purpose: 'backtest', skipped_checked: 0, requested_size: 200, sample_size: 0, available: 7, resolved: 31, capped_to: null, enough_replies: false, min_replies: 20,
      allowance_short: null, calls: 31, estimate_micro_usd: 5_000, recipients: [{ role: 'draft', source: 'server', provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5', calls: 31, micro_usd: 5_000 }],
      allowance: null, minutes: 2, draft: server, judge: server, sorting: { sort_size: 31, considered: 31, capped_to: null, calls: 31, micro_usd: 5_000 }, per_model: [], sample_of: null, procedure_sources_left_out: 0,
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><BacktestDialog onClose={() => {}} onStarted={() => {}} openRun={(children) => children} addProvider={null} pickDrafts={null} /></QueryClientProvider>);
    expect(await screen.findByRole('button', { name: 'Sort 31' })).toBeEnabled();
    expect(screen.getByText('7 have an agent reply, under 20: it sorts your inbox instead.')).toBeInTheDocument();
    expect(screen.getByText('Sorts your latest tickets; nothing is replayed or scored.')).toBeInTheDocument();
    expect(screen.getByText('Sorted by')).toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Knowledge' })).not.toBeInTheDocument();
    expect(screen.getByText('one for each conversation sorted')).toBeInTheDocument();
  });
});
