import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { backtestSchema, backtestsApi, estimateSchema } from '../../api/backtests';
import type { BacktestEstimate } from '../../api/backtests';
import { ConflictError } from '../../api/client';
import { BacktestDialog } from './backtest-dialog';

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const server = { source: 'server', provider_id: null, provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5', calls: 200, micro_usd: 300_000 };
function estimate(overrides: Partial<BacktestEstimate> = {}): BacktestEstimate {
  return estimateSchema.parse({
    knowledge: 'as_of_reply', purpose: 'backtest', skipped_checked: 0, requested_size: 200, sample_size: 120, available: 120, resolved: 130, capped_to: null, enough_replies: true, min_replies: 20,
    allowance_short: null, calls: 240, estimate_micro_usd: 400_000, recipients: [{ role: 'draft_and_judge', source: 'server', provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5', calls: 240, micro_usd: 400_000 }],
    allowance: { left_micro_usd: 4_000_000, limit_micro_usd: 5_000_000 }, minutes: 12, draft: server, judge: server, sorting: null, per_model: [], sample_of: null, procedure_sources_left_out: 0, ...overrides,
  });
}
const started = backtestSchema.parse({
  id: id(1), state: 'queued', error_code: null, trigger: 'manual', knowledge: 'as_of_reply', purpose: 'backtest', requested_size: 200,
  counts: { sampled: 120, drafted: 0, scored: 0, failed: 0, pending: 120, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 }, replies: { with_reply: 120, resolved: 130 }, kb_left_out: 0,
  draft: server, judge: server, grader_version: 'grade-1', estimate_micro_usd: 400_000, cost_micro_usd: null, provider_cost: null, seconds_per_draft: null,
  requested_by: null, stopped_by: null, created_at: '2026-11-29T02:12:00Z', started_at: null, finished_at: null, totals: { close: 0, partly: 0, off: 0 }, by_tag: [], by_cause: [], by_type: [], sorting: null, group_id: id(1), group_position: 1, sample_of_run_id: null, procedures: [], by_procedure: [], procedure_sources_left_out: 0, group: [], before: null,
});

afterEach(() => { vi.restoreAllMocks(); });

function open(onStarted = vi.fn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}><BacktestDialog onClose={() => {}} onStarted={onStarted} openRun={(children) => <a href="#">{children}</a>}
    addProvider={<a href="#">Add your own provider</a>} pickDrafts={<a href="#">Open Reply drafts</a>} /></QueryClientProvider>);
  return onStarted;
}

describe('the run dialog', () => {
  it('shows who receives what and what it costs before anything is sent, the count field first', async () => {
    vi.spyOn(backtestsApi, 'estimate').mockResolvedValue(estimate());
    open();
    expect(await screen.findByText('About $0.40')).toBeInTheDocument();
    expect(screen.getByText('Colliedesk AI')).toBeInTheDocument();
    expect(screen.getByText('$4.00 of $5.00 left')).toBeInTheDocument();
    const count = screen.getByRole('spinbutton', { name: 'Conversations' });
    expect(count).toHaveFocus();
    // The placeholder is the count the estimate uses: min(200, available).
    expect(count).toHaveAttribute('placeholder', '120');
    expect(screen.getByText('The scorer also reads what your agents sent.')).toBeInTheDocument();
  });

  it('sends the estimate it showed; a changed one is shown and the button says its cost', async () => {
    vi.spyOn(backtestsApi, 'estimate').mockResolvedValueOnce(estimate()).mockResolvedValue(estimate({ estimate_micro_usd: 520_000 }));
    const start = vi.spyOn(backtestsApi, 'start').mockRejectedValueOnce(new ConflictError('changed', { code: 'backtest_estimate_changed' })).mockResolvedValue(started);
    const onStarted = open();
    await screen.findByText('About $0.40');
    fireEvent.click(screen.getByRole('button', { name: 'Run backtest' }));
    await waitFor(() => expect(start).toHaveBeenCalledWith(expect.objectContaining({ estimate_micro_usd: 400_000, knowledge: 'as_of_reply' }), expect.any(String)));
    expect(await screen.findByText('The estimate changed. Check it and run again.')).toBeInTheDocument();
    fireEvent.click(await screen.findByRole('button', { name: 'Run for $0.52' }));
    await waitFor(() => expect(onStarted.mock.calls[0]?.[0]).toEqual(started));
    expect(start).toHaveBeenLastCalledWith(expect.objectContaining({ estimate_micro_usd: 520_000 }), expect.any(String));
  });

  it('an allowance that cannot pay for 20 replays says how much is left and needed, and Run stays off', async () => {
    vi.spyOn(backtestsApi, 'estimate').mockResolvedValue(estimate({ allowance_short: { needed_micro_usd: 70_000, left_micro_usd: 50_000, replays: 20 } }));
    open();
    expect(await screen.findByText(/\$0\.05 of AI left this month; 20 replays need about \$0\.07\./)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Run backtest' })).toBeDisabled();
  });

  it('a run already live is a refusal with the way to it', async () => {
    vi.spyOn(backtestsApi, 'estimate').mockResolvedValue(estimate());
    vi.spyOn(backtestsApi, 'start').mockRejectedValue(new ConflictError('running', { code: 'backtest_running' }));
    open();
    await screen.findByText('About $0.40');
    fireEvent.click(screen.getByRole('button', { name: 'Run backtest' }));
    expect(await screen.findByText(/A backtest is already running\./)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open it' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Run backtest' })).toBeDisabled();
  });

  it('a failed estimate says so with Try again, never "API 500"', async () => {
    vi.spyOn(backtestsApi, 'estimate').mockRejectedValue(new Error('API 500'));
    open();
    expect(await screen.findByText('The estimate could not be read.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
    expect(screen.queryByText('API 500')).not.toBeInTheDocument();
  });
});
