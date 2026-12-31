import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { backtestSchema, backtestsApi, estimateSchema } from '../../api/backtests';
import type { Backtest, BacktestEstimate, BacktestList } from '../../api/backtests';
import { createQueryClient } from '../../query-client';

// The router's Link is a plain link here: these pages are read for their words and requests, not their navigation.
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, className, onClick }: { children: ReactNode; className?: string; onClick?: () => void }) => <a href="#" className={className} onClick={onClick}>{children}</a>,
  useNavigate: () => vi.fn(),
}));

const { BacktestReportRoute, BacktestRowRoute } = await import('./backtest-route');
const { aiProcedureApi } = await import('../../api/ai-procedures');
const { BacktestImportLine, BacktestResultsCard, BacktestSettingsPanel } = await import('./backtest-entry');
const { api, ConflictError, NotFoundError } = await import('../../api/client');

const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const model = { source: 'server' as const, provider_id: null, provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5' };
const longModel = 'openrouter/anthropic/claude-sonnet-5-5-extended-context-preview-2026-11-very-long-name';
const counts = { sampled: 200, drafted: 200, scored: 200, failed: 0, pending: 0, removed: 0, sorted: 0, sort_size: 0, sort_pending: 0, no_procedure: 0, pick_failed: 0 };
function run(overrides: Partial<Backtest> = {}): Backtest {
  return backtestSchema.parse({
    id: id(1), state: 'finished', error_code: null, trigger: 'manual', knowledge: 'as_of_reply', purpose: 'backtest', requested_size: 200, counts,
    replies: { with_reply: 388, resolved: 400 }, kb_left_out: 0, draft: model, judge: model, grader_version: 'grade-1', estimate_micro_usd: 710_000,
    cost_micro_usd: 700_000, provider_cost: null, seconds_per_draft: 4, requested_by: { id: id(9), name: 'Mai' }, stopped_by: null,
    created_at: '2026-11-29T02:12:00Z', started_at: '2026-11-29T02:12:00Z', finished_at: '2026-11-29T02:38:00Z',
    totals: { close: 82, partly: 72, off: 46 }, by_tag: [], by_cause: [], by_type: [], sorting: null, group_id: id(1), group_position: 1, sample_of_run_id: null, procedures: [], by_procedure: [], procedure_sources_left_out: 0, group: [], before: null,  ...overrides,
  });
}
function estimate(overrides: Partial<BacktestEstimate> = {}): BacktestEstimate {
  const own = { source: 'provider', provider_id: id(5), provider_label: 'OpenRouter', model: longModel, calls: 230, micro_usd: null };
  return estimateSchema.parse({
    knowledge: 'as_of_reply', purpose: 'backtest', skipped_checked: 0, requested_size: 200, sample_size: 200, available: 230, resolved: 240, capped_to: null, enough_replies: true, min_replies: 20,
    allowance_short: null, calls: 400, estimate_micro_usd: 710_000, recipients: [{ role: 'draft_and_judge', ...own, calls: 400 }], allowance: null, minutes: 25,
    draft: own, judge: own, sorting: null, per_model: [], sample_of: null, procedure_sources_left_out: 0, ...overrides,
  });
}
const admin = ['ai_settings:update', 'conversations:read', 'messages:read', 'results:read'];

afterEach(() => { vi.restoreAllMocks(); });

function show(node: ReactNode, { runs = [run()], firstRun = null, permissions = admin, timezone = 'UTC' }: { runs?: Backtest[]; firstRun?: BacktestList['first_run']; permissions?: string[]; timezone?: string } = {}) {
  vi.spyOn(api, 'me').mockResolvedValue({ permissions, timezone } as never);
  const list = vi.spyOn(backtestsApi, 'list').mockResolvedValue({ items: runs, first_run: firstRun });
  const get = vi.spyOn(backtestsApi, 'get').mockImplementation((runId) => {
    const found = runs.find((item) => item.id === runId);
    return found ? Promise.resolve(found) : Promise.reject(new NotFoundError());
  });
  const rows = vi.spyOn(backtestsApi, 'rows').mockResolvedValue({ items: [{ conversation_id: id(30), number: 18342, subject: 'Charged twice', tags: [], state: 'scored',
    score: 'off', cause: 'needed_lookup', similarity: 0.18, procedure: null, handed_off: false, replay_at: '2026-10-02T03:10:00Z', error_code: null }], total: 1, next_before: null });
  // The app's own query client: its retry rules are part of what is checked.
  const client = createQueryClient();
  render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
  return { list, get, rows };
}

describe('the report', () => {
  it('a run of another workspace (or deleted) is "not found", asked once, with the way to the latest', async () => {
    const { get } = show(<BacktestReportRoute runId={id(77)} search={{}} onSearch={() => {}} />);
    expect(await screen.findByRole('heading', { name: 'No backtest with this link in this workspace' })).toBeInTheDocument();
    expect(screen.getByText('It may have been deleted, or the link is for another workspace.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open the latest backtest' })).toBeInTheDocument();
    expect(screen.queryByText('The backtest could not be loaded')).not.toBeInTheDocument();
    await new Promise((resolve) => setTimeout(resolve, 1200));
    expect(get).toHaveBeenCalledTimes(1);
  });

  it('without results:read nothing is asked and the page says which permission it needs', async () => {
    const { list } = show(<BacktestReportRoute search={{}} onSearch={() => {}} />, { permissions: ['conversations:read'] });
    expect(await screen.findByRole('heading', { name: 'Seeing the backtest needs the Read results permission' })).toBeInTheDocument();
    expect(list).not.toHaveBeenCalled();
  });

  it('times are in the viewer’s zone, and the header names it', async () => {
    show(<BacktestReportRoute search={{}} onSearch={() => {}} />, { timezone: 'Asia/Ho_Chi_Minh' });
    expect(await screen.findByText(/Run Nov 29, 9:12\sAM by Mai/)).toBeInTheDocument();
    expect(screen.getByText('Times in Asia/Ho_Chi_Minh')).toBeInTheDocument();
  });

  it('a stop at 1 of 10 before any score says so with the same counts, and shows "—", never 0%', async () => {
    show(<BacktestReportRoute search={{}} onSearch={() => {}} />, { runs: [run({ state: 'cancelled', error_code: 'cancelled', stopped_by: { id: id(9), name: 'Mai' },
      counts: { ...counts, sampled: 10, drafted: 1, scored: 0, pending: 9 }, totals: { close: 0, partly: 0, off: 0 } })] });
    const notice = await screen.findByText('Stopped by Mai at 1 of 10.');
    expect(notice.parentElement).toHaveTextContent('Stopped by Mai at 1 of 10. Nothing was scored, so there are no scores yet.');
    expect(screen.getByText('0 of 10 scored')).toBeInTheDocument();
    expect(screen.getAllByText('—').length).toBeGreaterThanOrEqual(3);
    expect(screen.queryByText('0%')).not.toBeInTheDocument();
  });

  it('without messages:read the rows are listed as plain text, with the permission they need', async () => {
    show(<BacktestReportRoute search={{}} onSearch={() => {}} />, { permissions: ['results:read', 'conversations:read'] });
    expect(await screen.findByText('Opening the drafts needs the Read messages permission.')).toBeInTheDocument();
    const subject = await screen.findByText('Charged twice');
    expect(subject.closest('a')).toBeNull();
    // Without ai_settings:update there is nothing to run, stop or delete.
    expect(screen.queryByRole('button', { name: 'Run backtest' })).not.toBeInTheDocument();
    expect(screen.getByText('An admin can run the backtest again.')).toBeInTheDocument();
  });

  it('with messages:read each row opens its side by side', async () => {
    show(<BacktestReportRoute search={{}} onSearch={() => {}} />);
    const subject = await screen.findByText('Charged twice');
    expect(subject.closest('a')).not.toBeNull();
    expect(screen.queryByText('Opening the drafts needs the Read messages permission.')).not.toBeInTheDocument();
  });

  it('reads the rows again when the run ends, so no row is left saying the run stopped', { timeout: 10_000 }, async () => {
    const row = { conversation_id: id(30), number: 18342, subject: 'Charged twice', tags: [], state: 'queued' as const,
      score: null, cause: null, similarity: null, procedure: null, handed_off: false, replay_at: '2026-10-02T03:10:00Z', error_code: null };
    let ended = false;
    const { get, rows } = show(<BacktestReportRoute search={{}} onSearch={() => {}} />, { runs: [run({ state: 'running', finished_at: null })] });
    // The last poll reads the rows and the run at once: the rows are still the ones from before the end.
    rows.mockImplementation(() => Promise.resolve({ items: [ended ? { ...row, state: 'scored', score: 'close' } : row], total: 1, next_before: null }));
    await screen.findByText('Charged twice');
    get.mockImplementation(async () => { await new Promise((done) => setTimeout(done, 50)); ended = true; return run(); });
    await waitFor(() => expect(within(screen.getByText('Charged twice').closest('tr, li') as HTMLElement).getByText('Close')).toBeInTheDocument(), { timeout: 8_000 });
  });

  it('two runs of one minute read apart in the picker by their seconds, the model in full', async () => {
    show(<BacktestReportRoute search={{}} onSearch={() => {}} />, { runs: [
      run({ id: id(1), created_at: '2026-11-29T02:12:40Z', draft: { ...model, model: longModel } }),
      run({ id: id(2), group_id: id(2), created_at: '2026-11-29T02:12:05Z', draft: { ...model, model: longModel } }),
    ] });
    const picker = await screen.findByRole('combobox', { name: 'Run' });
    const options = within(picker).getAllByRole('option').map((option) => option.textContent);
    expect(options[0]).toMatch(/^Nov 29, 2:12:40\sAM · 200 conversations · openrouter\//);
    expect(options[0]).not.toBe(options[1]);
  });
});

describe('Stop', () => {
  it('is off while it is on its way, and a Stop that fails says so instead of nothing', async () => {
    let refuse: (error: Error) => void = () => {};
    const stop = vi.spyOn(backtestsApi, 'stop').mockImplementation(() => new Promise((_resolve, reject) => { refuse = reject; }));
    show(<BacktestReportRoute search={{}} onSearch={() => {}} />, { runs: [run({ state: 'running', finished_at: null, counts: { ...counts, drafted: 40, scored: 40, pending: 160 } })] });
    const button = await screen.findByRole('button', { name: 'Stop' });
    fireEvent.click(button);
    await waitFor(() => expect(button).toBeDisabled());
    fireEvent.click(button);
    expect(stop).toHaveBeenCalledTimes(1);
    refuse(new Error('API 500'));
    expect(await screen.findByRole('alert')).toHaveTextContent('The backtest could not be stopped. Try again.');
    expect(button).toBeEnabled();
  });

  it('a Stop from the Settings tab that fails says so', async () => {
    vi.spyOn(backtestsApi, 'stop').mockRejectedValue(new Error('API 500'));
    show(<BacktestSettingsPanel isAdmin timezone="UTC" />, { runs: [run({ state: 'running', finished_at: null, counts: { ...counts, drafted: 40, scored: 40, pending: 160 } })] });
    fireEvent.click(await screen.findByRole('button', { name: /^Actions for the run of/ }));
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Stop' }));
    expect(await screen.findByText('The backtest could not be stopped. Try again.')).toBeInTheDocument();
  });
});

describe('the own key’s Confirm', () => {
  it('confirms the estimate shown in one press; a changed estimate shows the new cost and asks again', async () => {
    vi.spyOn(backtestsApi, 'estimate').mockResolvedValueOnce(estimate()).mockResolvedValue(estimate({ estimate_micro_usd: 840_000 }));
    const start = vi.spyOn(backtestsApi, 'start').mockRejectedValueOnce(new ConflictError('The estimate changed', { code: 'backtest_estimate_changed' }))
      .mockResolvedValue(run({ state: 'queued' }));
    show(<BacktestReportRoute search={{}} onSearch={() => {}} />, { runs: [], firstRun: { reason: 'own_key', import_finished_at: '2026-11-29T01:40:00Z' } });
    expect(await screen.findByRole('heading', { name: 'Confirm the estimate to run your backtest' })).toBeInTheDocument();
    expect(screen.getByText(/Import finished Nov 29/)).toBeInTheDocument();
    expect(screen.getByText('The scorer also reads what your agents sent. Nothing reaches a customer.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Confirm and run' }));
    await waitFor(() => expect(start).toHaveBeenCalledWith(expect.objectContaining({ estimate_micro_usd: 710_000 }), expect.any(String)));
    expect(await screen.findByRole('alert')).toHaveTextContent('The estimate changed. Check it and confirm again.');
    fireEvent.click(await screen.findByRole('button', { name: 'Confirm for $0.84' }));
    await waitFor(() => expect(start).toHaveBeenLastCalledWith(expect.objectContaining({ estimate_micro_usd: 840_000 }), expect.any(String)));
  });

  it('someone who cannot confirm is told it waits for an admin', async () => {
    show(<BacktestReportRoute search={{}} onSearch={() => {}} />, { runs: [], firstRun: { reason: 'own_key', import_finished_at: '2026-11-29T01:40:00Z' },
      permissions: ['results:read', 'conversations:read'] });
    expect(await screen.findByRole('heading', { name: 'The backtest waits for an admin' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Confirm and run' })).not.toBeInTheDocument();
  });
});

describe('a row side by side', () => {
  it('without messages:read is a locked card, and the text is never asked for', async () => {
    const row = vi.spyOn(backtestsApi, 'row');
    show(<BacktestRowRoute runId={id(1)} conversationId={id(30)} search={{}} />, { permissions: ['results:read', 'conversations:read'] });
    expect(await screen.findByRole('heading', { name: 'Reading the drafts needs the Read messages permission' })).toBeInTheDocument();
    expect(row).not.toHaveBeenCalled();
  });

  it('a row taken out of the backtest says so, not that the connection failed', async () => {
    vi.spyOn(backtestsApi, 'row').mockRejectedValue(new NotFoundError());
    show(<BacktestRowRoute runId={id(1)} conversationId={id(30)} search={{}} />);
    expect(await screen.findByRole('heading', { name: 'This conversation is no longer in the backtest.' })).toBeInTheDocument();
    expect(screen.getByText('An import undo or a deleted run took it out.')).toBeInTheDocument();
  });
});

describe('the entries', () => {
  it('the Results card shows the three numbers of a finished run', async () => {
    show(<BacktestResultsCard isAdmin timezone="UTC" />);
    expect(await screen.findByText('41%')).toBeInTheDocument();
    expect(screen.getByText(/200 of 200 scored · Nov 29/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open the backtest' })).toBeInTheDocument();
  });

  it('the Results card and the import line say a stop before any score from the same counts as the report', async () => {
    const stopped = run({ state: 'cancelled', error_code: 'cancelled', counts: { ...counts, sampled: 10, drafted: 1, scored: 0, pending: 9 }, totals: { close: 0, partly: 0, off: 0 } });
    show(<><BacktestResultsCard isAdmin timezone="UTC" /><BacktestImportLine isAdmin /></>, { runs: [stopped] });
    expect(await screen.findAllByText('AI backtest: no draft scored')).toHaveLength(2);
    expect(screen.getByText('Stopped at 1 of 10. Nothing was scored.')).toBeInTheDocument();
  });

  it('the own key’s first run is "Review and confirm" on Results, the import line and the Settings tab, with no Run beside it', async () => {
    vi.spyOn(backtestsApi, 'estimate').mockResolvedValue(estimate());
    show(<><BacktestResultsCard isAdmin timezone="UTC" /><BacktestImportLine isAdmin /><BacktestSettingsPanel isAdmin timezone="UTC" steps={{ openFeatures: () => {}, addProvider: () => {} }} /></>,
      { runs: [], firstRun: { reason: 'own_key', import_finished_at: '2026-11-29T01:40:00Z' } });
    expect(await screen.findAllByText('Confirm the estimate to run your backtest')).toHaveLength(3);
    expect(screen.getAllByRole('link', { name: 'Review and confirm' })).toHaveLength(3);
    // It is the one thing to do in the Settings tab, so it is that tab's primary; on Results and an import it is a plain key.
    const primary = (link: HTMLElement) => link.classList.contains('primary-action');
    expect(screen.getAllByRole('link', { name: 'Review and confirm' }).filter(primary)).toHaveLength(1);
    expect(primary(within(screen.getByRole('region', { name: 'Backtest' })).getByRole('link', { name: 'Review and confirm' }))).toBe(true);
    expect(screen.getByText('Your drafts use your own key: about $0.71.')).toBeInTheDocument();
    expect(screen.getByText('200 conversations · OpenRouter · about $0.71 on your key')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Run backtest' })).not.toBeInTheDocument();
  });

  it('a run with too few replies tells on Results and the import line what its sorting found', async () => {
    const few = run({ state: 'not_enough_replies', error_code: 'not_enough_replies', counts: { ...counts, sampled: 0, drafted: 0, scored: 0, sorted: 31, sort_size: 31 },
      totals: { close: 0, partly: 0, off: 0 } });
    const full = { ...few, sorting: { state: 'done' as const, sort_size: 31, sorted: 31, failed: 0, automated: 10, marked_spam: 0, removed: 0, cost_micro_usd: null,
      needs: { code_change: 0, lookup: 5, knowledge: 16, operation: 0 }, types: null, from_run: null } };
    show(<><BacktestResultsCard isAdmin timezone="UTC" /><BacktestImportLine isAdmin /></>, { runs: [few] });
    vi.spyOn(backtestsApi, 'get').mockResolvedValue(full);
    expect(await screen.findAllByText('Automated mail: 10 of 31 (32%)')).toHaveLength(2);
    expect(screen.getAllByText('Too few agent replies to replay')).toHaveLength(2);
  });

  it('after a comparison the Results card shows a model that finished with scores, never a cancelled one’s 0%', async () => {
    const group = (n: number, over: Partial<Backtest>) => run({ id: id(n), group_id: id(1), group_position: n, ...over });
    show(<BacktestResultsCard isAdmin timezone="UTC" />, { runs: [
      group(1, { state: 'cancelled', error_code: 'cancelled', started_at: null, counts: { ...counts, drafted: 0, scored: 0, pending: 200 }, totals: { close: 0, partly: 0, off: 0 } }),
      group(2, { totals: { close: 88, partly: 70, off: 42 } }),
    ] });
    expect(await screen.findByText('44%')).toBeInTheDocument();
    expect(screen.queryByText('0%')).not.toBeInTheDocument();
  });

  it('the Settings tab names a block and its step instead of an enabled Run', async () => {
    const openFeatures = vi.fn();
    vi.spyOn(backtestsApi, 'estimate').mockRejectedValue(new ConflictError('Reply drafts has no model.', { code: 'ai_feature_off' }));
    const { aiApi } = await import('../../api/ai');
    vi.spyOn(aiApi, 'settings').mockResolvedValue({ server: { models: { draft: ['claude-haiku-5-5'] } }, providers: [] } as never);
    show(<BacktestSettingsPanel isAdmin timezone="UTC" steps={{ openFeatures, addProvider: () => {} }} />, { runs: [] });
    fireEvent.click(await screen.findByRole('button', { name: 'Open Reply drafts' }));
    expect(openFeatures).toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Run backtest' })).not.toBeInTheDocument();
    expect(screen.queryByText('No run yet. It starts after an import when drafts are on.')).not.toBeInTheDocument();
  });

  it('the Settings tab lists runs with their time, and a live run locks Run with why', async () => {
    show(<BacktestSettingsPanel isAdmin timezone="UTC" />, { runs: [
      run({ id: id(2), state: 'running', counts: { ...counts, sampled: 230, drafted: 47, scored: 45, pending: 183 }, created_at: '2026-11-29T03:02:00Z' }),
      run({ id: id(3), state: 'cancelled', error_code: 'cancelled', started_at: null, counts: { ...counts, drafted: 0, scored: 0, pending: 200 } }),
    ] });
    expect(await screen.findByText('Replaying 47 of 230')).toBeInTheDocument();
    expect(screen.getByText('Cancelled')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Nov 29, 2026, 3:02\sAM/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Run backtest' })).toBeDisabled();
  });
});

describe('tries of procedures', () => {
  const tally = { id: id(20), name: 'Refund request', version: 4, chosen: 61, scored: 50, close: 36, partly: 9, off: 5, needed_lookup: 0, handed_off: 2 };
  const trial = () => run({ purpose: 'procedures', procedures: [{ id: id(20), name: 'Refund request', version: 4 }], by_procedure: [tally] });

  it('reads the rows of the procedure the address names, and drops what is not one', async () => {
    const { rows } = show(<BacktestReportRoute runId={id(1)} search={{ procedure: id(20), handed_off: true }} onSearch={() => {}} />, { runs: [trial()] });
    await waitFor(() => expect(rows).toHaveBeenCalledWith(id(1), { procedure: id(20), handed_off: true }, undefined));
    rows.mockClear();
    show(<BacktestReportRoute runId={id(1)} search={{ procedure: 'x y', handed_off: 'yes' } as never} onSearch={() => {}} />, { runs: [trial()] });
    await waitFor(() => expect(vi.mocked(backtestsApi.rows)).toHaveBeenCalledWith(id(1), {}, undefined));
  });

  it('says which procedure was edited since the try', async () => {
    vi.spyOn(aiProcedureApi, 'list').mockResolvedValue({ items: [{ id: id(20), version: 5 } as never], limit: 50, live_limit: 20, suggestion: null });
    show(<BacktestReportRoute runId={id(1)} search={{}} onSearch={() => {}} />, { runs: [trial()], permissions: [...admin, 'ai_assist:read'] });
    expect(await screen.findByText('Refund request changed since: this run tried version 4, the newest is version 5.')).toBeInTheDocument();
  });

  it('is not what the Results card or the import line tell of: they tell of the newest backtest', async () => {
    const older = run({ id: id(2), group_id: id(2), created_at: '2026-11-20T02:12:00Z' });
    show(<><BacktestResultsCard isAdmin timezone="UTC" /><BacktestImportLine isAdmin /></>, { runs: [trial(), older] });
    expect(await screen.findByText(/200 of 200 scored · Nov 20/)).toBeInTheDocument();
  });

  it('is named in the list of runs', async () => {
    show(<BacktestSettingsPanel isAdmin timezone="UTC" />, { runs: [trial()] });
    expect(await screen.findByText(/^Procedures · 200 conversations/)).toBeInTheDocument();
  });
});
