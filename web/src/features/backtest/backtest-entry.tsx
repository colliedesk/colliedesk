import { useState } from 'react';
import type { ReactNode } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { backtestScores, backtestsApi } from '../../api/backtests';
import type { Backtest } from '../../api/backtests';
import { formatDateTime } from '../../lib/format-date';
import { LockedReason } from '../../ui/help-tip';
import { Part, PartUnavailable } from '../../ui/lazy-part';
import { RowMenu } from '../settings/row-menu';
import { isLive, noRun, retryAnswered, useBacktestOffer, useBacktestRuns } from './backtest-data';
import type { NoRun } from './backtest-data';
import { backtestEntryMessages as m, replayed } from './backtest-entry-messages';
import { backtestPart } from './backtest-part';
import { modelName, percent, shares } from './backtest-format';
import './backtest-entry.css';

// The AI backtest where people already are: its card on Results, its line on a finished import, and the Backtest tab
// of Settings → AI. Each says where the newest run is, or why none ran, with its one next step. The report, its
// dialog and its words load with their own chunk (backtest-part.ts).

const backtests = (items: Backtest[]) => items.filter((item) => item.purpose !== 'procedures');

// shownRun is the run an entry tells of: the newest comparison's model that runs now, or, once none runs, its first
// model with scores (one cancelled or stopped at 0 has no number), or its first.
function shownRun(items: Backtest[]): Backtest | undefined {
  // A try of procedures is no backtest of the drafts: its numbers are of the procedures tried.
  const newest = backtests(items)[0];
  if (!newest) return undefined;
  const group = items.filter((item) => item.group_id === newest.group_id).sort((a, b) => a.group_position - b.group_position);
  if (group.some(isLive)) return group.find((item) => item.state === 'running' || item.state === 'queued') ?? group[0];
  return group.find((item) => item.counts.scored > 0) ?? group[0];
}

// SettingsSteps are the next steps drawn inside Settings → AI itself: a link to that page would leave it where it
// is, so the page switches to its own tab or opens Add provider.
export interface SettingsSteps { openFeatures: () => void; addProvider: () => void }

interface Line { title: string; help?: string; action?: ReactNode }

// noRunLine is the line of a workspace with no run, in the words every entry uses; primary marks the one next step.
function noRunLine(state: NoRun | undefined, isAdmin: boolean, waitsForKey: boolean, short: boolean, steps?: SettingsSteps): Line | undefined {
  const button = (label: string, to: string, step?: () => void) => step
    ? <button type="button" className="primary-action" onClick={step}>{label}</button>
    : <Link to={to} className={short ? 'button' : 'button primary-action'}>{label}</Link>;
  if (!isAdmin) return waitsForKey ? { title: m.waitsForAdmin, help: short ? undefined : m.adminConfirmsShort, action: <Link to="/results/backtest" className="button">{short ? m.open : m.openBacktest}</Link> }
    : { title: m.noRunYet, help: m.adminRunsOne };
  if (!state) return undefined;
  switch (state.kind) {
    case 'blocked':
      if (state.block === 'add_provider') return { title: m.noProviderTitle, help: short ? undefined : m.noProviderHelp, action: button(m.addProvider, '/settings/ai', steps?.addProvider) };
      if (state.block === 'pick_drafts') return { title: m.pickDraftsTitle, help: short ? undefined : m.pickDraftsShort, action: button(m.pickDrafts, '/settings/ai', steps?.openFeatures) };
      if (state.block === 'refused') return { title: m.cannotStartTitle, help: state.message };
      return { title: m.estimateFailed, help: m.loadFailedHelp };
    case 'allowance': return { title: m.allowanceTooLowTitle, help: m.allowanceShort(m.usd(state.left), state.replays, m.usd(state.needed)), action: button(m.addOwnProvider, '/settings/ai', steps?.addProvider) };
    case 'nothing': return { title: m.nothingTitle, help: short ? undefined : m.nothingHelp, action: <Link to="/settings/data" className={short ? 'button' : 'button primary-action'}>{m.openImport}</Link> };
    case 'allowance_sort': return { title: m.allowanceTooLowTitle, help: m.allowanceNoSort(m.usd(state.left)), action: button(m.addOwnProvider, '/settings/ai', steps?.addProvider) };
    case 'own_key': {
      const cost = state.estimate.estimate_micro_usd !== null ? m.usd(state.estimate.estimate_micro_usd) : null;
      return { title: m.confirmTitle, help: short ? m.importConfirmHelp(cost) : steps ? m.confirmLineFull(state.estimate.sample_size, state.estimate.draft.provider_label, cost)
        : m.confirmLine(state.estimate.sample_size, cost), action: <Link to="/results/backtest" className={short ? 'button' : 'button primary-action'}>{m.reviewConfirm}</Link> };
    }
    case 'offer': return { title: short ? m.importOffer : m.draftsOffTitle, help: state.draftsOff && short ? m.draftsOffShort : state.sortOnly ? m.sortOnlyLead : m.tabLead,
      action: steps ? undefined : <Link to="/results/backtest" className={short ? 'button' : 'button primary-action'}>{m.runBacktest}</Link> };
  }
}

// runLine is the newest run in one line: live, scored, stopped before any score, or too few replies (with what its
// sorting found, from its report: the list carries no sorting).
function runLine(run: Backtest, report?: Backtest): Line {
  const { counts } = run;
  if (isLive(run)) return { title: m.replaying(replayed(counts), counts.sampled), help: m.replayingHelp };
  if (run.state === 'not_enough_replies') {
    const s = report?.sorting;
    return { title: m.notEnoughTitle, help: s && s.sorted > 0 ? m.automatedLine(s.automated, s.sorted, percent(s.automated, s.sorted)) : undefined };
  }
  // A run that scored nothing has no share to tell: never "0%".
  if (counts.scored === 0) return { title: m.nothingScored, help: m.nothingScoredHelp(replayed(counts), counts.sampled) };
  const close = shares(run.totals).close;
  return { title: run.state === 'finished' ? m.ready(close) : m.partClose(close, counts.scored, counts.sampled) };
}

// useSortedReport reads the report of a run with too few replies, for the line of what its sorting found.
function useSortedReport(run: Backtest | undefined) {
  const id = run?.state === 'not_enough_replies' ? run.id : undefined;
  return useQuery({ queryKey: ['backtest', id], queryFn: () => backtestsApi.get(id ?? ''), enabled: id !== undefined, retry: retryAnswered }).data;
}

function useNoRun(isAdmin: boolean) {
  const runs = useBacktestRuns();
  const none = runs.data !== undefined && backtests(runs.data.items).length === 0;
  const offer = useBacktestOffer(isAdmin && none);
  const state = runs.data && none ? noRun(runs.data, offer) : undefined;
  return { runs, state, waitsForKey: runs.data?.first_run?.reason === 'own_key', waiting: isAdmin && offer.waiting };
}

function EntryLine({ line, className }: { line: Line; className: string }) {
  return <div className={className}><div><strong>{line.title}</strong>{line.help && <span>{line.help}</span>}</div>
    {line.action && <div className="button-row">{line.action}</div>}</div>;
}

// BacktestImportLine is the one line of a finished import's card. Its buttons are secondary: the card's own primary
// is Open inbox.
export function BacktestImportLine({ isAdmin }: { isAdmin: boolean }) {
  const { runs, state, waitsForKey, waiting } = useNoRun(isAdmin);
  const newest = shownRun(runs.data?.items ?? []);
  const report = useSortedReport(newest);
  if (!runs.data || waiting) return null;
  const run = newest ? runLine(newest, report) : undefined;
  const line = newest && run ? { ...run, help: isLive(newest) || newest.state === 'not_enough_replies' ? run.help : undefined,
    action: <Link to="/results/backtest/$runId" params={{ runId: newest.id }} className="button">{m.open}</Link> }
    : noRunLine(state, isAdmin, waitsForKey, true);
  return line ? <EntryLine line={line} className="bt-entry bt-import-line" /> : null;
}

// BacktestResultsCard is the AI backtest's card on Results: the newest run's three numbers, or its line.
export function BacktestResultsCard({ isAdmin, timezone }: { isAdmin: boolean; timezone: string }) {
  const { runs, state, waitsForKey, waiting } = useNoRun(isAdmin);
  const newest = shownRun(runs.data?.items ?? []);
  const report = useSortedReport(newest);
  if (!runs.data || waiting) return null;
  const scored = newest && !isLive(newest) && newest.counts.scored > 0 ? newest : undefined;
  const share = scored ? shares(scored.totals) : undefined;
  const line = newest ? { ...runLine(newest, report), action: <Link to="/results/backtest/$runId" params={{ runId: newest.id }} className="button">{m.openBacktest}</Link> }
    : noRunLine(state, isAdmin, waitsForKey, false);
  if (!line) return null;
  return <section className="results-card bt-results" aria-labelledby="results-backtest">
    <header><h2 id="results-backtest">{m.title}</h2>
      {scored && <span className="results-muted">{m.scoredOf(scored.counts.scored, scored.counts.sampled)} · {formatDateTime(scored.created_at, timezone)}</span>}</header>
    {scored && share ? <div className="bt-entry"><div><p className="bt-entry-scores">{backtestScores.map((score) => <span key={score}>
      <span className="bt-score" data-score={score}>{m.score[score]}</span> <b>{share[score]}%</b></span>)}</p></div>
      <div className="button-row">{line.action}</div></div>
      : <EntryLine line={line} className="bt-entry" />}
  </section>;
}

// BacktestSettingsPanel is the Backtest tab of Settings → AI: Run, and the runs, newest first.
export function BacktestSettingsPanel({ timezone, isAdmin, steps }: { timezone: string; isAdmin: boolean; steps?: SettingsSteps }) {
  const navigate = useNavigate();
  const client = useQueryClient();
  const { runs, state, waitsForKey } = useNoRun(isAdmin);
  const [dialog, setDialog] = useState<{ kind: 'run' } | { kind: 'delete'; run: Backtest }>();
  const stop = useMutation({ mutationFn: backtestsApi.stop, onSuccess: () => void client.invalidateQueries({ queryKey: ['backtests'] }) });
  const items = runs.data?.items ?? [];
  const running = items.some(isLive);
  // Run is offered only when one can start: otherwise the tab says why and gives the next step, as the report does.
  const why = backtests(items).length === 0 && state?.kind !== 'offer' ? noRunLine(state, isAdmin, waitsForKey, false, steps) : undefined;
  const preload = backtestPart.preload;
  // The dialog comes with the report's chunk: while it loads after a press, Run keeps its label, busy.
  const part = backtestPart.use(false);
  const loading = dialog !== undefined && part.status === 'loading';
  const stateWord = (run: Backtest) => run.state === 'running' ? m.runState.running(replayed(run.counts), run.counts.sampled)
    : run.state === 'finished' ? m.runState.finished(shares(run.totals).close)
      : run.state === 'cancelled' && run.started_at === null ? m.runState.cancelledBefore : m.runState[run.state];
  const canRun = isAdmin && runs.data !== undefined && (backtests(items).length > 0 || state?.kind === 'offer');
  return <section className="panel" aria-label={m.tab}>
    <div className="bt-tab-top">
      <div><strong>{m.title}</strong><span>{m.tabLead}</span></div>
      {canRun && (running ? <div className="button-row bt-locked"><button type="button" className="primary-action" disabled aria-describedby="bt-running-why">{m.runBacktest}</button>
        <LockedReason id="bt-running-why" label={m.runBacktest} text={m.alreadyRunning} /></div>
        : <div className="button-row"><button type="button" className="primary-action" aria-busy={loading || undefined} onPointerEnter={preload} onFocus={preload}
          onClick={() => setDialog({ kind: 'run' })}>{m.runBacktest}</button></div>)}
    </div>
    {/* With a block, a single line replaces Run: it names the block and its step (no "No run yet" under it). */}
    {why && <div className="bt-tab-top bt-tab-why"><div><strong>{why.title}</strong>{why.help && <span>{why.help}</span>}</div>
      {why.action && <div className="button-row">{why.action}</div>}</div>}
    {stop.isError && <p className="bt-tab-foot error-copy" role="alert">{m.stopFailed}</p>}
    {runs.isError && <p className="bt-tab-foot error-copy" role="alert">{m.loadFailed}. <button type="button" onClick={() => void runs.refetch()}>{m.retry}</button></p>}
    {runs.data && items.length === 0 && !why && <p className="bt-tab-foot muted-copy">{m.tabEmpty}</p>}
    {items.length > 0 && <ul className="bt-runs">{items.map((run) => {
      const when = formatDateTime(run.created_at, timezone, { year: true });
      return <li key={run.id}>
        {/* With its time: two runs of one day read apart. */}
        <div><Link to="/results/backtest/$runId" params={{ runId: run.id }}>{when}</Link>
          <span>{run.purpose === 'procedures' && `${m.procedureRun} · `}{m.runLine(run.counts.sampled, run.knowledge === 'as_of_reply', '')}{modelName(run.draft.model)}</span></div>
        <span className={`status ${isLive(run) ? 'ai-st-run' : 'ai-st-off'}`}>{stateWord(run)}</span>
        <span className="bt-cost">{run.cost_micro_usd !== null ? m.usd(run.cost_micro_usd) : ''}</span>
        {isAdmin ? <RowMenu label={`the run of ${formatDateTime(run.created_at, timezone)}`} items={[
          { key: 'open', label: m.open, onSelect: () => void navigate({ to: '/results/backtest/$runId', params: { runId: run.id } }) },
          ...(isLive(run) ? [{ key: 'stop', label: m.stop, onSelect: () => { if (!stop.isPending) stop.mutate(run.id); } }] : []),
          { key: 'delete', label: m.delete, danger: true, onSelect: () => setDialog({ kind: 'delete', run }) },
        ]} /> : <span />}
      </li>;
    })}</ul>}
    {runs.data && (isAdmin ? items.length > 0 && <p className="bt-tab-foot muted-copy">{m.tabFoot}</p> : <p className="bt-tab-foot muted-copy">{m.adminRuns}</p>)}
    {dialog && <Part part={backtestPart} failed={<PartUnavailable />} render={({ BacktestDialog, DeleteBacktestDialog }) => dialog.kind === 'run'
      ? <BacktestDialog onClose={() => setDialog(undefined)} openRun={(children) => <Link to="/results/backtest">{children}</Link>}
        addProvider={<button type="button" className="link-button" onClick={() => { setDialog(undefined); steps?.addProvider(); }}>{m.addOwnProvider}</button>}
        pickDrafts={<button type="button" className="link-button" onClick={() => { setDialog(undefined); steps?.openFeatures(); }}>{m.pickDrafts}</button>}
        onStarted={(started) => { setDialog(undefined); void client.invalidateQueries({ queryKey: ['backtests'] }); void navigate({ to: '/results/backtest/$runId', params: { runId: started.id } }); }} />
      : <DeleteBacktestDialog run={dialog.run} timezone={timezone} onClose={() => setDialog(undefined)} onDeleted={() => setDialog(undefined)} />} />}
  </section>;
}
