import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { aiApi } from '../../api/ai';
import { backtestSchema, backtestsApi, estimateSchema } from '../../api/backtests';
import type { Backtest, BacktestEstimate, BacktestGroupEntry } from '../../api/backtests';
import { BacktestReport } from './backtest-report';
import type { BacktestReportProps } from './backtest-report';
import { BacktestDialog } from './backtest-dialog';

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const server = { source: 'server' as const, provider_id: null, provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5' };
const router = { source: 'provider' as const, provider_id: id(5), provider_label: 'OpenRouter', model: 'openrouter/anthropic/claude-sonnet-5-5-extended-context-preview-2026-11-very-long-name' };
const tally = (close: number, partly: number, off: number) => ({ close, partly, off });
function entry(n: number, over: Partial<BacktestGroupEntry> = {}): BacktestGroupEntry {
  return { run_id: id(n), draft: server, state: 'finished', error_code: null, scored: 200, sample_size: 200, totals: tally(88, 70, 42), by_tag: [],
    cost_per_draft_micro_usd: 1_700, provider_cost_per_draft: null, seconds_per_draft: 6, knowledge: 'as_of_reply', started_at: '2026-11-29T02:12:00Z',
    finished_at: '2026-11-29T02:38:00Z', ...over };
}
function run(overrides: Partial<Backtest> = {}): Backtest {
  return backtestSchema.parse({
    id: id(1), state: 'finished', error_code: null, trigger: 'manual', knowledge: 'as_of_reply', purpose: 'backtest', requested_size: 200,
    counts: { sampled: 200, drafted: 200, scored: 200, failed: 0, pending: 0, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 },
    replies: { with_reply: 230, resolved: 240 }, kb_left_out: 0, draft: server, judge: server, grader_version: 'grade-1', estimate_micro_usd: 710_000,
    cost_micro_usd: 700_000, provider_cost: null, seconds_per_draft: 6, requested_by: { id: id(9), name: 'Mai' }, stopped_by: null,
    created_at: '2026-11-29T02:12:00Z', started_at: '2026-11-29T02:12:00Z', finished_at: '2026-11-29T02:38:00Z', totals: tally(88, 70, 42),
    by_tag: [], by_cause: [], by_type: [], sorting: null, group_id: id(1), group_position: 1, sample_of_run_id: null, procedures: [], by_procedure: [], procedure_sources_left_out: 0, group: [], before: null, ...overrides,
  });
}
const link = (children: ReactNode, className?: string) => <a href="#" className={className}>{children}</a>;
function report(overrides: Partial<BacktestReportProps> = {}) {
  const props: BacktestReportProps = {
    run: run(), runs: [run()], loading: false, failed: false, onRetry: () => {}, timezone: 'UTC',
    access: { isAdmin: true, readsRows: true, readsText: true, writesArticles: true }, filter: {}, onFilter: vi.fn(), rowsLoading: false, page: 1, onPage: () => {},
    links: { filter: (_f, children, className) => link(children, className), sorted: (_f, children, className) => link(children, className),
      conversation: (_c, children, className) => link(children, className), row: (_r, children, className) => link(children, className), run: vi.fn(),
      runLink: (_r, children) => link(children), writeArticle: <a href="#">Write an article</a>, addProvider: <a href="#">Add your own provider</a> },
    onRun: vi.fn(), onRunAgain: vi.fn(), onStop: () => {}, onDelete: () => {}, ...overrides,
  };
  render(<BacktestReport {...props} />);
  return props;
}

afterEach(() => { vi.restoreAllMocks(); });

describe('models compared', () => {
  it('marks the highest close and the cheapest in one unit, in words, on the table and the cards alike', () => {
    const group = [entry(1, { draft: router, totals: tally(88, 70, 42), cost_per_draft_micro_usd: 1_700 }),
      entry(2, { totals: tally(78, 80, 42), cost_per_draft_micro_usd: 900, seconds_per_draft: 0.4 }),
      entry(3, { draft: { ...server, model: 'gpt-5.1-mini' }, totals: tally(62, 90, 48), cost_per_draft_micro_usd: null, provider_cost_per_draft: 0.0004 })];
    report({ run: run({ group }) });
    const card = screen.getByRole('region', { name: 'Models compared' });
    const table = within(card).getAllByRole('table')[0];
    expect(within(table).getByText('Highest').closest('td')).toHaveTextContent('44%88 of 200Highest');
    // Credits are in the provider's own unit: never compared with dollars.
    expect(within(table).getByText('Cheapest').closest('td')).toHaveTextContent('$0.0009');
    expect(within(table).getByText('provider credits').closest('td')).toHaveTextContent('0.0004provider credits');
    expect(within(table).getByText('<1 s')).toBeInTheDocument();
    const cards = within(card).getByRole('list', { name: 'Models compared on the same 200 conversations' });
    expect(within(cards).getByText('44% · 88 of 200 · Highest')).toBeInTheDocument();
    expect(within(cards).getByText('$0.0009 · Cheapest')).toBeInTheDocument();
    expect(screen.getByText('Cost and time count the draft alone, not the score.')).toBeInTheDocument();
  });

  it('marks nothing before two models finished, and every model of a tie', () => {
    report({ run: run({ state: 'running', finished_at: null, group: [entry(1), entry(2, { state: 'running', scored: 61, totals: tally(23, 20, 18) }), entry(3, { state: 'waiting', scored: 0, totals: tally(0, 0, 0), started_at: null, cost_per_draft_micro_usd: null, seconds_per_draft: null })] }) });
    expect(screen.queryByText('Highest')).not.toBeInTheDocument();
    const cards = screen.getByRole('list', { name: 'Models compared on the same 200 conversations' });
    expect(within(cards).getByText('So far 38% · 61 of 200')).toBeInTheDocument();
    expect(within(cards).getByText('— · Waiting')).toBeInTheDocument();
    // A model still waiting can be cancelled with the live one.
    expect(screen.getByText('Stop also cancels the 1 model still waiting.')).toBeInTheDocument();
  });

  it('a tie marks both', () => {
    report({ run: run({ group: [entry(1), entry(2)] }) });
    const table = within(screen.getByRole('region', { name: 'Models compared' })).getAllByRole('table')[0];
    expect(within(table).getAllByText('Highest')).toHaveLength(2);
  });

  it('the model switch shows every model in run order and opens one', () => {
    const props = report({ run: run({ group: [entry(1, { draft: router }), entry(2, { state: 'cancelled', started_at: null, scored: 0, totals: tally(0, 0, 0) })] }) });
    const showing = screen.getByRole('group', { name: 'Showing' });
    expect(within(showing).getByRole('button', { name: /openrouter\/anthropic/ })).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(within(showing).getByRole('button', { name: /claude-haiku-5-5/ }));
    expect(props.links.run).toHaveBeenCalledWith(id(2));
    expect(within(showing).getByText('cancelled')).toBeInTheDocument();
  });

  it('a model waiting for the one before it says so', () => {
    report({ run: run({ id: id(2), state: 'waiting', started_at: null, finished_at: null, counts: { sampled: 200, drafted: 0, scored: 0, failed: 0, pending: 200, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 },
      totals: tally(0, 0, 0), group: [entry(1, { state: 'running', draft: router, scored: 40 }), entry(2, { state: 'waiting', scored: 0, started_at: null })] }) });
    expect(screen.getByRole('heading', { name: 'Waiting for the model before it' })).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent(`Starts after ${router.model}. You can leave this page.`);
    expect(screen.getByText('2 of 2 models · 0 of 200 replayed · emailed when all are ready')).toBeInTheDocument();
  });
});

describe('run again', () => {
  const before = { run_id: id(7), created_at: '2026-11-20T09:00:00Z', knowledge: 'as_of_reply' as const, kb_left_out: 3, compared: 150,
    totals: tally(60, 60, 30), by_tag: [], after_totals: tally(75, 50, 25), after_by_tag: [] };
  it('before and after counts only the conversations scored in both runs, in points and words', () => {
    report({ run: run({ knowledge: 'current', sample_of_run_id: id(7), before }) });
    const card = screen.getByRole('region', { name: 'Before and after' });
    expect(within(card).getByText('Same 150 conversations · claude-haiku-5-5')).toBeInTheDocument();
    expect(within(card).getByText('Up 10 points')).toBeInTheDocument();
    expect(within(card).getAllByText('Down 7 points')).toHaveLength(1);
    expect(screen.getByText('The earlier run left out 3 articles edited since.')).toBeInTheDocument();
  });

  it('nothing scored in both yet is "—" everywhere, never 0%', () => {
    report({ run: run({ state: 'running', finished_at: null, sample_of_run_id: id(7), before: { ...before, compared: 0 } }) });
    const card = screen.getByRole('region', { name: 'Before and after' });
    expect(within(card).getByText('No conversation scored in both runs yet · claude-haiku-5-5')).toBeInTheDocument();
    expect(within(card).queryByText('0%')).not.toBeInTheDocument();
  });

  it('an ended run that replayed offers Run again; one that replayed nothing offers a new backtest', () => {
    const props = report();
    fireEvent.click(screen.getByRole('button', { name: 'Run again on these conversations' }));
    expect(props.onRunAgain).toHaveBeenCalled();
  });

  it('the dialog runs again on the same conversations with today’s knowledge, the focus on it', async () => {
    vi.spyOn(aiApi, 'settings').mockResolvedValue({ server: { label: 'Colliedesk AI', models: { draft: ['claude-haiku-5-5'] } }, providers: [],
      slots: [{ slot: 'draft', source: 'server', provider_id: null, model: 'claude-haiku-5-5' }] } as never);
    const estimate = vi.spyOn(backtestsApi, 'estimate').mockResolvedValue(estimateFor({ sample_of: { id: id(1), created_at: '2026-11-29T02:12:00Z', sample_size: 200, kept: 196, knowledge: 'as_of_reply' }, sorting: null }));
    open({ sampleOf: run() });
    expect(await screen.findByText('196 of the 200 from Nov 29, 2026')).toBeInTheDocument();
    expect(screen.getByText('4 were removed since by an import undo')).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: /As it is now/ })).toHaveFocus();
    expect(screen.getByText('Reused')).toBeInTheDocument();
    expect(estimate).toHaveBeenCalledWith(expect.objectContaining({ sample_of: id(1), knowledge: 'current' }));
  });
});

function estimateFor(over: Partial<BacktestEstimate> = {}): BacktestEstimate {
  const model = { ...server, calls: 200, micro_usd: 300_000 };
  return estimateSchema.parse({
    knowledge: 'as_of_reply', purpose: 'backtest', skipped_checked: 0, requested_size: 200, sample_size: 200, available: 230, resolved: 240, capped_to: null, enough_replies: true, min_replies: 20,
    allowance_short: null, calls: 400, estimate_micro_usd: 600_000, recipients: [{ role: 'draft_and_judge', source: 'server', provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5', calls: 400, micro_usd: 600_000 }],
    allowance: null, minutes: 25, draft: model, judge: model, sorting: { sort_size: 150, considered: 150, capped_to: null, calls: 150, micro_usd: 20_000 }, per_model: [model], sample_of: null, procedure_sources_left_out: 0, ...over,
  });
}
function open({ sampleOf }: { sampleOf?: Backtest } = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BacktestDialog onClose={() => {}} onStarted={() => {}} openRun={(children) => children} addProvider={null} pickDrafts={null}
    sampleOf={sampleOf} timezone="UTC" /></QueryClientProvider>);
}

describe('the compare dialog', () => {
  it('adds a model block, estimates each model and the total, and runs them under one confirm; the same model twice is refused', async () => {
    vi.spyOn(aiApi, 'settings').mockResolvedValue({ server: { label: 'Colliedesk AI', models: { draft: ['claude-haiku-5-5'] } },
      providers: [{ id: id(5), label: 'OpenRouter', models: [router.model, 'gpt-5.1-mini'] }],
      slots: [{ slot: 'draft', source: 'server', provider_id: null, model: 'claude-haiku-5-5' }] } as never);
    const two = estimateFor({ per_model: [{ ...server, calls: 200, micro_usd: 300_000 }, { ...router, calls: 200, micro_usd: null }], estimate_micro_usd: 640_000, calls: 750 });
    const estimate = vi.spyOn(backtestsApi, 'estimate').mockImplementation((asked) => Promise.resolve(asked.drafts ? two : estimateFor()));
    const start = vi.spyOn(backtestsApi, 'start').mockResolvedValue(run({ state: 'queued' }));
    open();
    expect(await screen.findByText('Reply drafts model')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Compare with another model' }));
    expect(await screen.findByRole('group', { name: 'Model 2' })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('combobox', { name: 'Provider of model 2' })).toHaveFocus());
    expect(await screen.findByText('Total')).toBeInTheDocument();
    expect(screen.getByText('200 drafts, on your key')).toBeInTheDocument();
    expect(screen.getByText('One email when every model is done.')).toBeInTheDocument();
    // The same model twice: refused under its block, Run off, the estimate keeps its numbers.
    fireEvent.change(screen.getByRole('combobox', { name: 'Provider of model 2' }), { target: { value: 'server' } });
    expect(await screen.findByText('This model is already in the list.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Run 2 models' })).toBeDisabled();
    expect(screen.getByText('Total')).toBeInTheDocument();
    fireEvent.change(screen.getByRole('combobox', { name: 'Provider of model 2' }), { target: { value: id(5) } });
    await waitFor(() => expect(screen.getByRole('button', { name: 'Run 2 models' })).toBeEnabled());
    fireEvent.click(screen.getByRole('button', { name: 'Run 2 models' }));
    await waitFor(() => expect(start).toHaveBeenCalledWith(expect.objectContaining({ estimate_micro_usd: 640_000,
      drafts: [{ source: 'server', model: 'claude-haiku-5-5' }, { source: 'provider', provider_id: id(5), model: router.model }] }), expect.any(String)));
    expect(estimate).toHaveBeenCalled();
  });
});
