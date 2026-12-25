import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { autoAnswerApi } from '../../api/auto-answer';
import type { AutoAnswerReplay } from '../../api/auto-answer';
import { backtestsApi, estimateSchema } from '../../api/backtests';
import { InvalidRequestError } from '../../api/client';
import type { Backtest, BacktestFilter } from '../../api/backtests';
import { AutoAnswerReplayCard } from './backtest-auto-answer';
import { BacktestDialog } from './backtest-dialog';

// The check of the workspace for auto-answer on #99's report and run dialog (#281 PR 5).

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
afterEach(() => { vi.restoreAllMocks(); });

const workspace = { source: 'replay' as const, has_import: true, needed: 300, replay: null, drafts_model: 'claude-sonnet-5-5', history_used_up: false, resolved_to_recheck: 0, gate: 'open' as const, missing: [] };
function replay(change: Partial<AutoAnswerReplay> = {}): AutoAnswerReplay {
  return { run_id: id(1), model: 'claude-sonnet-5-5', judge_model: 'claude-haiku-5-5', finished_at: '2026-11-28T10:00:00Z', drafted: 312, sendable: 240, handed: 72, wrong: 0, needs_action: 4, needs_actions: false,
    needed: 300, not_a_gate: '', decides: true, opens: true, workspace: { ...workspace, replay: null }, ...change };
}
const run = (change: Partial<Backtest> = {}) => ({ id: id(1), state: 'finished', purpose: 'auto_answer_gate', finished_at: '2026-11-28T10:00:00Z', ...change }) as Backtest;
const filter = (next: BacktestFilter, children: ReactNode, className?: string) => <a href={`?auto_answer=${next.auto_answer ?? ''}#rows`} className={className}>{children}</a>;

function card(data: AutoAnswerReplay | Error, props: { run?: Backtest; isAdmin?: boolean; readsRows?: boolean } = {}) {
  const spy = data instanceof Error ? vi.spyOn(autoAnswerApi, 'replay').mockRejectedValue(data) : vi.spyOn(autoAnswerApi, 'replay').mockResolvedValue(data);
  const onCheck = vi.fn();
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    <AutoAnswerReplayCard run={props.run ?? run()} timezone="UTC" readsRows={props.readsRows ?? true} isAdmin={props.isAdmin ?? true} readsSettings filter={filter}
      runLink={(runId, children) => <a href={`/results/backtest/${runId}`}>{children}</a>} onCheck={onCheck} /></QueryClientProvider>);
  return { spy, onCheck };
}

describe('Auto-answer on replay', () => {
  it('says a passing check opens auto-answer, with its four numbers opening those replayed conversations', async () => {
    card(replay());
    expect(await screen.findByText('Opens auto-answer: 0 wrong in 312 drafted')).toBeVisible();
    expect(screen.getByRole('link', { name: '240 sendable as written: open these replayed conversations' })).toHaveAttribute('href', '?auto_answer=sendable#rows');
    expect(screen.getByRole('link', { name: '72 handed to a person: open these replayed conversations' })).toHaveAttribute('href', '?auto_answer=handed#rows');
    // A 0 is not a link: there is nothing to open.
    expect(screen.queryByRole('link', { name: /0 wrong/ })).toBeNull();
    expect(screen.getByRole('link', { name: 'See readiness' })).toHaveAttribute('href', '/settings/ai');
    expect(screen.getByText('As it was before each reply')).toBeVisible();
  });

  it('keeps auto-answer off on a wrong answer, says the next step, and an admin starts another check', async () => {
    const { onCheck } = card(replay({ wrong: 2, sendable: 238, opens: false, workspace: { ...workspace, gate: 'closed', missing: ['replay_wrong'] } }));
    expect(await screen.findByText('Keeps auto-answer off: 2 wrong in 312 drafted')).toBeVisible();
    expect(screen.getByRole('link', { name: '2 wrong: open these replayed conversations' })).toHaveAttribute('href', '?auto_answer=wrong#rows');
    expect(screen.getByText(/each needs 10 sent as written/)).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: 'Check another 400 past conversations' }));
    expect(onCheck).toHaveBeenCalled();
  });

  it('with past conversations used up, a wrong answer and a check of too few both say how many more to resolve, with no button', async () => {
    const first = card(replay({ wrong: 1, sendable: 239, opens: false, workspace: { ...workspace, gate: 'closed', missing: ['replay_wrong'], history_used_up: true, resolved_to_recheck: 249 } }));
    expect(await screen.findByText('Keeps auto-answer off: 1 wrong in 312 drafted')).toBeVisible();
    expect(screen.getByText('Check again when 249 more conversations are resolved. Meanwhile, fix the articles the wrong answers cited.')).toBeVisible();
    expect(screen.queryByRole('button', { name: /Check another/ })).toBeNull();
    first.spy.mockRestore();
    document.body.innerHTML = '';
    card(replay({ drafted: 250, sendable: 200, handed: 50, opens: false, workspace: { ...workspace, gate: 'closed', missing: ['replay_too_few'], history_used_up: true, resolved_to_recheck: 50 } }));
    expect(await screen.findByText('Too few past conversations are left to check. Check again when 50 more conversations are resolved.')).toBeVisible();
    expect(screen.queryByText(/each article earns it on its own/)).toBeNull();
    expect(screen.queryByRole('button', { name: /Check another/ })).toBeNull();
  });

  it('a check with too few after an earlier wrong one, past conversations used up, keeps auto-answer off and links the wrong one', async () => {
    card(replay({ drafted: 120, sendable: 100, handed: 20, opens: false, workspace: { ...workspace, gate: 'closed', missing: ['replay_wrong'], history_used_up: true, resolved_to_recheck: 249,
      replay: { run_id: id(2), model: 'claude-sonnet-5-5', judge_model: 'claude-haiku-5-5', finished_at: '2026-11-27T10:00:00Z', drafted: 330, sendable: 300, handed: 29, wrong: 1, needs_action: 0, needs_actions: false } } }));
    expect(await screen.findByText('Does not open auto-answer: only 120 drafted; it needs 300')).toBeVisible();
    expect(screen.getByText(/Check again when 249 more conversations are resolved\./)).toBeVisible();
    expect(screen.getByRole('link', { name: 'Open the 1 wrong of the earlier check' })).toHaveAttribute('href', `/results/backtest/${id(2)}?auto_answer=wrong#rows`);
    expect(screen.queryByText(/each article earns it on its own/)).toBeNull();
    expect(screen.queryByRole('button', { name: /Check another/ })).toBeNull();
  });

  it('says why a check does not open it: too few, or another model than drafts use now', async () => {
    const first = card(replay({ drafted: 120, sendable: 100, handed: 20, opens: false, workspace: { ...workspace, gate: 'closed', missing: ['replay_too_few'] } }));
    expect(await screen.findByText('Does not open auto-answer: only 120 drafted; it needs 300')).toBeVisible();
    first.spy.mockRestore();
    document.body.innerHTML = '';
    card(replay({ model: 'claude-sonnet-5-0', opens: false, decides: true, workspace: { ...workspace, gate: 'closed', missing: ['replay_model'] } }));
    expect(await screen.findByText('Does not open auto-answer: drafts now use claude-sonnet-5-5')).toBeVisible();
    expect(screen.getByRole('button', { name: 'Run the replay for claude-sonnet-5-5' })).toBeVisible();
    expect(screen.getByText('Drafts used this model then')).toBeVisible();
  });

  it('a passed check a newer one overruled says the newer one decides, with the way to it', async () => {
    card(replay({ opens: false, decides: false, workspace: { ...workspace, gate: 'closed', missing: ['replay_wrong'],
      replay: { run_id: id(2), model: 'claude-sonnet-5-5', judge_model: 'claude-haiku-5-5', finished_at: '2026-11-29T10:00:00Z', drafted: 330, sendable: 300, handed: 29, wrong: 1, needs_action: 0, needs_actions: false } } }));
    expect(await screen.findByText('Passed on Nov 28, 2026, but a newer check decides: 1 wrong on Nov 29, 2026')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Open the newer check' })).toHaveAttribute('href', `/results/backtest/${id(2)}`);
  });

  it('shows no card for a backtest people started or a run still going, and says when the numbers did not load', async () => {
    const { spy } = card(replay(), { run: run({ purpose: 'backtest' }) });
    expect(screen.queryByRole('heading', { name: 'Auto-answer on replay' })).toBeNull();
    expect(spy).not.toHaveBeenCalled();
    document.body.innerHTML = '';
    card(new InvalidRequestError('down'));
    // One retry first (query-client.ts), as every read of the app.
    expect(await screen.findByRole('alert', {}, { timeout: 4000 })).toHaveTextContent('The auto-answer numbers could not be loaded.');
  });

  it('an agent reads the verdict and the numbers as words, with no button', async () => {
    card(replay({ wrong: 2, opens: false, workspace: { ...workspace, gate: 'closed', missing: ['replay_wrong'] } }), { isAdmin: false, readsRows: false });
    expect(await screen.findByText('Keeps auto-answer off: 2 wrong in 312 drafted')).toBeVisible();
    expect(screen.queryByRole('link', { name: /open these replayed conversations/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /Check another/ })).toBeNull();
  });
});

describe('the run dialog as a check of the workspace', () => {
  const server = { source: 'server', provider_id: null, provider_label: 'Colliedesk AI', model: 'claude-sonnet-5-5', calls: 400, micro_usd: 600_000 };
  const estimate = estimateSchema.parse({
    knowledge: 'as_of_reply', purpose: 'auto_answer_gate', skipped_checked: 37, requested_size: 400, sample_size: 400, available: 900, resolved: 950, capped_to: null,
    enough_replies: true, min_replies: 20, allowance_short: null, calls: 800, estimate_micro_usd: 900_000,
    recipients: [{ role: 'draft_and_judge', source: 'server', provider_label: 'Colliedesk AI', model: 'claude-sonnet-5-5', calls: 800, micro_usd: 900_000 }],
    allowance: { left_micro_usd: 4_000_000, limit_micro_usd: 5_000_000 }, minutes: 30, draft: server, judge: server, sorting: null, per_model: [], sample_of: null, procedure_sources_left_out: 0,
  });

  it('asks the estimate for a check, shows what it replays as text, and starts it with the purpose only', async () => {
    const asked = vi.spyOn(backtestsApi, 'estimate').mockResolvedValue(estimate);
    const start = vi.spyOn(backtestsApi, 'start').mockReturnValue(new Promise(() => {}));
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <BacktestDialog gate onClose={() => {}} onStarted={() => {}} openRun={(children) => <a href="#">{children}</a>} addProvider={null} pickDrafts={null} /></QueryClientProvider>);
    expect(await screen.findByText('400 past conversations')).toBeVisible();
    expect(asked).toHaveBeenCalledWith({ purpose: 'auto_answer_gate' });
    expect(screen.getByRole('dialog', { name: 'Check AI on past conversations' })).toBeVisible();
    expect(screen.getByText('Skips 37 conversations already checked')).toBeVisible();
    expect(screen.getByText('Checks AI on past conversations not seen in a failed check.')).toBeVisible();
    // Nothing to type or pick: the count, the knowledge and the model are the server's.
    expect(screen.queryByRole('spinbutton')).toBeNull();
    expect(screen.queryByRole('radio')).toBeNull();
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Check 400 conversations' })); });
    await waitFor(() => expect(start).toHaveBeenCalledWith({ purpose: 'auto_answer_gate', estimate_micro_usd: 900_000 }, expect.any(String)));
  });
});
