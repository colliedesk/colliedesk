import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AIProcedure } from '../../api/ai-procedures';
import { backtestSchema, backtestsApi, estimateSchema } from '../../api/backtests';
import type { BacktestEstimate } from '../../api/backtests';
import { ConflictError } from '../../api/client';
import { pid, procedure } from '../settings/procedures/procedures-fixtures';

const navigate = vi.fn();
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="#">{children}</a>,
  useNavigate: () => navigate,
}));
const { ProcedureTrialDialog } = await import('./procedure-trial');

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const server = { source: 'server', provider_id: null, provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5', calls: 600, micro_usd: 4_100_000 };
function estimate(overrides: Record<string, unknown> = {}): BacktestEstimate {
  return estimateSchema.parse({
    knowledge: 'as_of_reply', purpose: 'procedures', skipped_checked: 0, requested_size: 200, sample_size: 200, available: 612, resolved: 700, capped_to: null, enough_replies: true, min_replies: 20,
    allowance_short: null, calls: 600, estimate_micro_usd: 4_100_000, recipients: [{ role: 'draft_and_judge', ...server }],
    allowance: { left_micro_usd: 21_400_000, limit_micro_usd: 30_000_000 }, minutes: 14, draft: server, judge: server, sorting: null, per_model: [], sample_of: null, procedure_sources_left_out: 0, ...overrides,
  });
}
const started = backtestSchema.parse({
  id: id(1), state: 'queued', error_code: null, trigger: 'manual', knowledge: 'as_of_reply', purpose: 'procedures', requested_size: 200,
  counts: { sampled: 200, drafted: 0, scored: 0, failed: 0, pending: 200, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 }, replies: { with_reply: 612, resolved: 700 }, kb_left_out: 0,
  draft: server, judge: server, grader_version: 'grade-1', estimate_micro_usd: 4_100_000, cost_micro_usd: null, provider_cost: null, seconds_per_draft: null,
  requested_by: null, stopped_by: null, created_at: '2026-12-24T10:00:00Z', started_at: null, finished_at: null, totals: { close: 0, partly: 0, off: 0 }, by_tag: [], by_cause: [], by_type: [], sorting: null,
  group_id: id(1), group_position: 1, sample_of_run_id: null, procedures: [], by_procedure: [], procedure_sources_left_out: 0, group: [], before: null,
});
const refund = procedure({ id: pid(1), name: 'Refund request', version: 4, live_version: 4 });
const late = procedure({ id: pid(2), name: 'Late delivery', version: 4, live_version: 3, tools: [{ server_id: id(7), tool: 'get_order', server_label: 'Orders', title: 'Get order', available: true, unavailable_reason: null }] });
const address = procedure({ id: pid(3), name: 'Change of address' });

afterEach(() => { vi.restoreAllMocks(); navigate.mockReset(); });

function open({ procedures = [refund, late, address], only, shown = estimate() }: { procedures?: AIProcedure[]; only?: string; shown?: BacktestEstimate } = {}) {
  const asked = vi.spyOn(backtestsApi, 'estimate').mockResolvedValue(shown);
  const onClose = vi.fn();
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <ProcedureTrialDialog procedures={procedures} only={only} onClose={onClose} onAddProvider={() => {}} /></QueryClientProvider>);
  return { asked, onClose };
}
const box = (name: RegExp) => screen.getByRole('checkbox', { name });
const submit = () => screen.getByRole('button', { name: /^Try / });

describe('the dialog that tries procedures on past conversations', () => {
  it('takes the focus when it opens, so Escape closes it', async () => {
    const { onClose } = open();
    expect(screen.getByRole('spinbutton', { name: 'Conversations' })).toHaveFocus();
    fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
    expect(onClose).toHaveBeenCalled();
  });

  it('ticks every procedure with the version it would try, and says what the most it can cost is', async () => {
    const { asked } = open();
    expect(await screen.findByText('At most $4.10')).toBeInTheDocument();
    expect(box(/^Refund request version 4$/)).toBeChecked();
    expect(box(/^Late delivery version 4, live is 3$/)).toBeChecked();
    expect(box(/^Change of address version 1, not live$/)).toBeChecked();
    expect(screen.getByText('At most 600')).toBeInTheDocument();
    expect(screen.getByText('one to pick, one to write, one to score')).toBeInTheDocument();
    expect(screen.getByText('$21.40 of $30.00 left this month')).toBeInTheDocument();
    expect(screen.getByText('About 14 min')).toBeInTheDocument();
    expect(screen.getByText('you can leave this page')).toBeInTheDocument();
    expect(screen.getByRole('spinbutton', { name: 'Conversations' })).toHaveAttribute('placeholder', '200');
    expect(submit()).toHaveTextContent('Try for up to $4.10');
    expect(asked).toHaveBeenLastCalledWith({ purpose: 'procedures', procedures: [pid(1), pid(2), pid(3)], sample_size: undefined });
  });

  it('says nothing is looked up only while a procedure that looks things up is ticked', async () => {
    open();
    expect(await screen.findByText(/Nothing is looked up: other systems show today’s data/)).toBeInTheDocument();
    expect(screen.getByText('Nothing reaches a customer. You get an email when it is ready.')).toBeInTheDocument();
    fireEvent.click(box(/^Late delivery/));
    expect(screen.queryByText(/Nothing is looked up/)).not.toBeInTheDocument();
  });

  it('from one row ticks only that one, and cannot run with none ticked', async () => {
    open({ only: pid(2) });
    await screen.findByText('At most 600');
    expect(box(/^Late delivery/)).toBeChecked();
    expect(box(/^Refund request/)).not.toBeChecked();
    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    expect(submit()).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Select all' }));
    await waitFor(() => expect(submit()).toBeEnabled());
  });

  it('shows five procedures and the rest behind Show all, the one it was opened from among the five', async () => {
    const many = Array.from({ length: 8 }, (_, n) => procedure({ id: pid(n + 1), name: `Procedure ${n + 1}` }));
    open({ procedures: many, only: pid(8) });
    await screen.findByText('At most 600');
    expect(screen.getAllByRole('checkbox')).toHaveLength(5);
    expect(box(/^Procedure 8 /)).toBeChecked();
    fireEvent.click(screen.getByRole('button', { name: 'Show all 8' }));
    expect(screen.getAllByRole('checkbox')).toHaveLength(8);
  });

  it('on your own key says how many it tries, not a price it cannot promise', async () => {
    const own = { ...server, source: 'provider', provider_id: id(5), provider_label: 'OpenRouter', micro_usd: null };
    open({ shown: estimate({ estimate_micro_usd: null, allowance: null, recipients: [{ role: 'draft_and_judge', ...own }], draft: own, judge: own }) });
    expect(await screen.findByText('Billed by your provider')).toBeInTheDocument();
    expect(submit()).toHaveTextContent('Try 200 conversations');
  });

  it('cannot start with too few replies, and never says it would sort the inbox', async () => {
    open({ shown: estimate({ enough_replies: false, available: 4, sample_size: 4 }) });
    expect(await screen.findByText('4 have an agent reply, under 20.')).toBeInTheDocument();
    expect(submit()).toBeDisabled();
  });

  it('says how many conversations the procedures were written from are left out', async () => {
    open({ shown: estimate({ procedure_sources_left_out: 8 }) });
    await screen.findByText('At most 600');
    expect(screen.getByRole('spinbutton', { name: 'Conversations' })).toHaveAccessibleDescription(
      'Latest resolved, with an agent reply. 612 available. Leaves out 8 conversations these procedures were written from.');
  });

  it('counts one left out conversation as one, and says nothing when none is', async () => {
    open({ shown: estimate({ procedure_sources_left_out: 1 }) });
    expect(await screen.findByText(/Leaves out 1 conversation these procedures were written from\./)).toBeInTheDocument();
    cleanup();
    open();
    await screen.findByText('At most 600');
    expect(screen.queryByText(/Leaves out/)).not.toBeInTheDocument();
  });

  it('cannot start when every conversation was used to write the procedures, and says why', async () => {
    open({ shown: estimate({ enough_replies: false, available: 0, sample_size: 0, calls: 0, procedure_sources_left_out: 26 }) });
    expect(await screen.findByText('No conversation is left to try.')).toBeInTheDocument();
    expect(screen.getByText(/Leaves out 26 conversations these procedures were written from\./)).toBeInTheDocument();
    expect(submit()).toBeDisabled();
  });

  it('with too few left does not claim that only those have a reply', async () => {
    open({ shown: estimate({ enough_replies: false, available: 11, sample_size: 0, procedure_sources_left_out: 15 }) });
    expect(await screen.findByText('11 are left to try, under 20.')).toBeInTheDocument();
    expect(submit()).toBeDisabled();
  });

  it('cannot start what the included AI left this month does not cover', async () => {
    open({ shown: estimate({ allowance_short: { needed_micro_usd: 4_100_000, left_micro_usd: 1_000_000, replays: 40 } }) });
    await screen.findByText('At most 600');
    expect(submit()).toBeDisabled();
  });

  it('cannot start a second run while one is running', async () => {
    vi.spyOn(backtestsApi, 'start').mockRejectedValue(new ConflictError('running', { code: 'backtest_running' }));
    open();
    await screen.findByText('At most 600');
    fireEvent.click(submit());
    expect(await screen.findByText(/A backtest is already running/)).toBeInTheDocument();
    expect(submit()).toBeDisabled();
  });

  it('sends the estimate it showed and opens the report of the run it started', async () => {
    const start = vi.spyOn(backtestsApi, 'start').mockRejectedValueOnce(new ConflictError('changed', { code: 'backtest_estimate_changed' })).mockResolvedValue(started);
    const { asked, onClose } = open({ only: pid(1) });
    await screen.findByText('At most 600');
    fireEvent.click(submit());
    expect(await screen.findByText('The estimate changed. Check it and run again.')).toBeInTheDocument();
    // The numbers to check are read again.
    await waitFor(() => expect(asked.mock.calls.length).toBeGreaterThan(1));
    fireEvent.click(submit());
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/results/backtest/$runId', params: { runId: id(1) } }));
    expect(start).toHaveBeenLastCalledWith({ purpose: 'procedures', procedures: [pid(1)], sample_size: undefined, estimate_micro_usd: 4_100_000 }, expect.any(String));
    expect(onClose).toHaveBeenCalled();
  });
});
