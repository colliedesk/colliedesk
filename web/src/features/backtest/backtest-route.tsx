import { useCallback, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { api } from '../../api/client';
import { aiProcedureApi } from '../../api/ai-procedures';
import { backtestsApi } from '../../api/backtests';
import type { Backtest, BacktestEstimate, BacktestFilter, BacktestSortedFilter } from '../../api/backtests';
import { useCreateMutation } from '../../api/use-create';
import { can } from '../../lib/can';
import { formatDate, formatDateTime } from '../../lib/format-date';
import { Dialog } from '../../ui/dialog';
import { AutoAnswerReplayCard } from './backtest-auto-answer';
import { BacktestDialog } from './backtest-dialog';
import { errorCode, retryAnswered, groupLive, isLive, isNotFound, noRun, useBacktestOffer, useBacktestRuns } from './backtest-data';
import type { NoRun } from './backtest-data';
import { backtestMessages as m } from './backtest-messages';
import { BacktestReport, StateCard } from './backtest-report';
import type { BacktestAccess, BacktestLinks } from './backtest-report';
import { BacktestRowView } from './backtest-row';
import { modelName } from './backtest-format';
import '../results/results.css';
// The dialog's choices and estimate, and the progress bar, are the AI settings' own (a report opened from a link has not loaded them).
import '../settings/ai-settings.css';
import './backtest.css';

export { BacktestDialog };
export { ProcedureTrialDialog } from './procedure-trial';

// The address holds the rows' filters and page, and the sorted conversations' (sorted, need, match, spage).
export type BacktestSearch = BacktestFilter & BacktestSortedFilter & { page?: number; spage?: number };

// A run reads again while it, or another model of its comparison, is live.
const poll = (run: Backtest | undefined) => (groupLive(run) ? 3_000 : false);

// The address's procedure filters are checked here rather than by the route (app.tsx), which is in the first load.
const procedureFilter = ({ procedure, handed_off, ...rest }: BacktestFilter): BacktestFilter => ({ ...rest,
  ...(procedure && /^([0-9a-f-]{36}|none|failed)$/.test(procedure) ? { procedure } : {}), ...(handed_off === true ? { handed_off } : {}) });

// The links of a step in Settings → AI, from the report (a page of its own).
const settingsLink = (label: string, primary: boolean) => <Link to="/settings/ai/$" params={{ _splat: '' }} className={primary ? 'button primary-action' : 'button'}>{label}</Link>;

// DeleteBacktestDialog asks before a run's drafts and scores go for good. It opens on Cancel.
export function DeleteBacktestDialog({ run, timezone, onClose, onDeleted }: { run: Backtest; timezone: string; onClose: () => void; onDeleted: () => void }) {
  const client = useQueryClient();
  const remove = useMutation({
    mutationFn: () => backtestsApi.remove(run.id),
    onSuccess: () => {
      client.removeQueries({ queryKey: ['backtest', run.id] });
      void client.invalidateQueries({ queryKey: ['backtests'] });
      onDeleted();
    },
  });
  return <Dialog alert className="bt-delete" title={m.deleteTitle(formatDateTime(run.created_at, timezone))} onClose={onClose} onSubmit={() => remove.mutate()} closeLabel={m.cancel}
    footer={<><button type="button" className="ghost" onClick={onClose} autoFocus>{m.cancel}</button><button type="submit" className="ai-danger-solid" disabled={remove.isPending}>{m.deleteButton}</button></>}>
    {remove.isError && <p role="alert" className="error-copy">{remove.error.message}</p>}
    <p className="consequence" data-quiet="consequence">{m.deleteConsequence(run.counts.drafted + run.counts.failed, run.counts.sorted > 0)}</p>
    {run.group.length > 1 && <p className="results-muted" data-quiet="consequence">{m.deleteOthersStay(run.group.length - 1)}</p>}
    <p>{m.deleteKeeps}</p>
  </Dialog>;
}

// OwnKeyConfirm is the first run on the workspace's own key, waiting for an admin to confirm its estimate: one press
// runs it with the estimate shown; a 409 shows the new one, the focus on what changed.
function OwnKeyConfirm({ estimate, onStarted, onChange, onChanged }: { estimate: BacktestEstimate; onStarted: (run: Backtest) => void; onChange: () => void; onChanged: () => void }) {
  const [changed, setChanged] = useState(false);
  const [refusal, setRefusal] = useState<string>();
  const alertRef = useRef<HTMLParagraphElement>(null);
  const start = useCreateMutation({
    create: (body: { estimate_micro_usd: number | null }, key: string) => backtestsApi.start({ knowledge: 'as_of_reply', ...body }, key),
    onSuccess: onStarted,
    onError: (error) => {
      if (errorCode(error) === 'backtest_estimate_changed') { setChanged(true); onChanged(); } else setRefusal(error.message);
      requestAnimationFrame(() => alertRef.current?.focus());
    },
  });
  const cost = estimate.estimate_micro_usd !== null ? m.usd(estimate.estimate_micro_usd) : null;
  const draft = estimate.recipients.find((item) => item.role !== 'judge');
  return <StateCard title={m.confirmTitle} help={m.confirmHelp}
    action={<><button type="button" className="primary-action" disabled={start.isPending} onClick={() => { setRefusal(undefined); start.mutate({ estimate_micro_usd: estimate.estimate_micro_usd }); }}>
      {changed && cost ? m.confirmFor(cost) : m.confirmRun}</button><button type="button" onClick={onChange}>{m.confirmChange}</button></>}>
    {(changed || refusal) && <p className="error-copy" role="alert" tabIndex={-1} ref={alertRef}>{refusal ?? m.estimateChangedConfirm}</p>}
    <dl className="bt-facts">
      <div><dt>{m.replays}</dt><dd>{m.replaysValue(estimate.sample_size)}<small>{m.knowledgeThenShort}</small></dd></div>
      <div><dt>{m.sentTo}</dt><dd>{draft?.provider_label ?? estimate.draft.provider_label}<small>{modelName(estimate.draft.model)}</small></dd></div>
      <div><dt>{m.cost}</dt><dd>{cost ? m.costValue(cost) : m.costOnKey}<small>{m.callsMinutes(estimate.calls, Math.max(1, estimate.minutes))}</small></dd></div>
    </dl>
    <p className="results-muted" data-quiet="consequence">{m.confirmConsequence}</p>
  </StateCard>;
}

// NoRunCard is what a workspace without a run is told: an admin its offer, block or Confirm; anyone else who can act.
function NoRunCard({ state, isAdmin, waitsForKey, onRun, onStarted, onChanged }: {
  state?: NoRun; isAdmin: boolean; waitsForKey: boolean; onRun: () => void; onStarted: (run: Backtest) => void; onChanged: () => void;
}): ReactNode {
  if (!isAdmin) return waitsForKey ? <StateCard title={m.waitsForAdmin} help={m.adminConfirms} /> : <StateCard title={m.noRunYet} help={m.adminRunsOne} />;
  if (!state) return undefined;
  switch (state.kind) {
    case 'blocked':
      if (state.block === 'add_provider') return <StateCard title={m.noProviderTitle} help={m.noProviderHelp} action={settingsLink(m.addProvider, true)} />;
      if (state.block === 'pick_drafts') return <StateCard title={m.pickDraftsTitle} help={m.pickDraftsHelp} action={settingsLink(m.pickDrafts, true)} />;
      if (state.block === 'refused') return <StateCard title={m.cannotStartTitle} help={state.message} />;
      return <StateCard title={m.estimateFailed} help={m.loadFailedHelp} />;
    case 'allowance':
      return <StateCard title={m.allowanceTooLowTitle} help={m.allowanceShort(m.usd(state.left), state.replays, m.usd(state.needed))} warning action={settingsLink(m.addOwnProvider, true)} />;
    case 'nothing':
      return <StateCard title={m.nothingTitle} help={m.nothingHelp} action={<Link to="/settings/data" className="button primary-action">{m.openImport}</Link>} />;
    case 'allowance_sort':
      return <StateCard title={m.allowanceTooLowTitle} help={m.allowanceNoSort(m.usd(state.left))} warning action={settingsLink(m.addOwnProvider, true)} />;
    case 'own_key':
      return <OwnKeyConfirm estimate={state.estimate} onStarted={onStarted} onChange={onRun} onChanged={onChanged} />;
    case 'offer': {
      const cost = state.estimate.estimate_micro_usd;
      const price = cost !== null ? m.usd(cost) : null;
      return <StateCard title={m.draftsOffTitle} help={state.sortOnly ? m.draftsOffSortOnly(state.estimate.sorting?.sort_size ?? 0, price) : m.draftsOffHelp(state.estimate.sample_size, price)}
        foot={state.draftsOff ? m.draftsOffFoot : undefined} action={<button type="button" className="primary-action" onClick={onRun}>{m.runBacktest}</button>} />;
    }
  }
}

// BacktestReportRoute is /results/backtest (the newest run) and /results/backtest/$runId.
export function BacktestReportRoute({ runId, search, onSearch }: { runId?: string; search: BacktestSearch; onSearch: (search: BacktestSearch) => void }) {
  const navigate = useNavigate();
  const client = useQueryClient();
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const readsResults = can(me.data, 'results:read');
  const access: BacktestAccess = { isAdmin: can(me.data, 'ai_settings:update'), readsRows: can(me.data, 'conversations:read'), readsText: can(me.data, 'messages:read'),
    writesArticles: can(me.data, 'kb_articles:create') };
  const runs = useBacktestRuns(readsResults);
  const chosen = runId ?? runs.data?.items[0]?.id;
  // A 404 is an answer (query-client.ts does not ask again); the run polls while it is live.
  const run = useQuery({ queryKey: ['backtest', chosen], queryFn: () => backtestsApi.get(chosen ?? ''), enabled: readsResults && Boolean(chosen), retry: retryAnswered,
    refetchInterval: (query) => poll(query.state.data) });
  const { page = 1, spage = 1, sorted: sortedAs, need, match, ...asked } = search;
  const filter = procedureFilter(asked);
  // A try keeps the version of each procedure it read: one edited since is said.
  const tried = run.data?.purpose === 'procedures' ? run.data.procedures : [];
  const procedures = useQuery({ queryKey: ['ai-procedures'], queryFn: () => aiProcedureApi.list(), retry: false, enabled: tried.length > 0 && can(me.data, 'ai_assist:read') });
  const changed = tried.flatMap((item) => {
    const newest = procedures.data?.items.find((procedure) => procedure.id === item.id)?.version ?? item.version;
    return newest > item.version ? [{ name: item.name, tried: item.version, newest }] : [];
  });
  const sortedFilter: BacktestSortedFilter = { ...(sortedAs ? { sorted: sortedAs } : {}), ...(need ? { need } : {}), ...(match ? { match } : {}) };
  // Pages are read with the position the last one ended at; the pages already seen keep theirs.
  const [cursors, setCursors] = useState<Record<string, number>>({});
  const cursorKey = (n: number) => `${chosen}:${filter.score ?? ''}:${filter.cause ?? ''}:${filter.tag ?? ''}:${filter.auto_answer ?? ''}:${filter.procedure ?? ''}:${filter.handed_off ?? ''}:${n}`;
  // A page opened without the cursor that leads to it (a reload of ?page=3) starts again at the first.
  const known = page > 1 ? cursors[cursorKey(page)] : undefined;
  const shownPage = known === undefined ? 1 : page;
  const rows = useQuery({
    queryKey: ['backtest-rows', chosen, filter.score ?? null, filter.cause ?? null, filter.tag ?? null, filter.auto_answer ?? null, filter.procedure ?? null, filter.handed_off ?? null, known ?? 0],
    queryFn: () => backtestsApi.rows(chosen ?? '', filter, known), retry: retryAnswered, enabled: Boolean(chosen) && access.readsRows && run.isSuccess,
    refetchInterval: () => poll(run.data),
  });
  const sortedKey = (n: number) => `sorted:${chosen}:${sortedAs ?? ''}:${need ?? ''}:${match ?? ''}:${n}`;
  const sortedKnown = spage > 1 ? cursors[sortedKey(spage)] : undefined;
  const shownSortedPage = sortedKnown === undefined ? 1 : spage;
  const sorted = useQuery({
    queryKey: ['backtest-sorted', chosen, sortedAs ?? null, need ?? null, match ?? null, sortedKnown ?? 0],
    queryFn: () => backtestsApi.sorted(chosen ?? '', sortedFilter, sortedKnown), retry: retryAnswered, enabled: Boolean(chosen) && access.readsRows && Boolean(run.data?.sorting),
    refetchInterval: () => poll(run.data),
  });
  // The last poll read the rows and the run at once, so the rows can be from before the end: they are read once more.
  const live = groupLive(run.data);
  const wasLive = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!live && wasLive.current === chosen) {
      void client.invalidateQueries({ queryKey: ['backtest-rows', chosen] });
      void client.invalidateQueries({ queryKey: ['backtest-sorted', chosen] });
    }
    wasLive.current = live ? chosen : undefined;
  }, [live, chosen, client]);
  const offer = useBacktestOffer(access.isAdmin && runs.data !== undefined && runs.data.items.length === 0);
  const [dialog, setDialog] = useState<'run' | 'again' | 'delete' | 'gate'>();
  const stop = useMutation({
    // The comparison's live model is the one stopped (the models waiting after it go with it).
    mutationFn: () => backtestsApi.stop(run.data?.group.find((entry) => entry.state === 'running' || entry.state === 'queued')?.run_id ?? chosen ?? ''),
    onSuccess: (stopped) => {
      client.setQueryData(['backtest', stopped.id], stopped);
      void client.invalidateQueries({ queryKey: ['backtests'] });
      void client.invalidateQueries({ queryKey: ['backtest', chosen] });
      // What it sorted and replayed until the stop shows at once.
      void client.invalidateQueries({ queryKey: ['backtest-rows', chosen] });
      void client.invalidateQueries({ queryKey: ['backtest-sorted', chosen] });
    },
  });
  // After a delete the page h1 takes the focus (the button that opened the dialog is gone).
  const focusTitle = useRef(false);
  useEffect(() => {
    if (focusTitle.current && !runs.isFetching) { focusTitle.current = false; document.getElementById('bt-title')?.focus(); }
  });
  const timezone = me.data?.timezone ?? 'UTC';
  const links: BacktestLinks = {
    filter: (next, children, className) => <Link to={chosen ? '/results/backtest/$runId' : '/results/backtest'} params={{ runId: chosen ?? '' }}
      search={next} hash="rows" className={className}>{children}</Link>,
    sorted: (next, children, className) => <Link to={chosen ? '/results/backtest/$runId' : '/results/backtest'} params={{ runId: chosen ?? '' }}
      search={next} hash="sorted" className={className}>{children}</Link>,
    conversation: (conversationId, children, className) => <Link to="/conversations/$conversationId" params={{ conversationId }} className={className}>{children}</Link>,
    row: (conversationId, children, className) => <Link to="/results/backtest/$runId/$conversationId" params={{ runId: chosen ?? '', conversationId }}
      search={filter} className={className}>{children}</Link>,
    run: (next) => void navigate({ to: '/results/backtest/$runId', params: { runId: next } }),
    runLink: (next, children) => <Link to="/results/backtest/$runId" params={{ runId: next }}>{children}</Link>,
    writeArticle: <Link to="/knowledge/new" className="results-sublink">{m.writeArticle}</Link>,
    addProvider: settingsLink(m.addOwnProvider, false),
  };
  const onStarted = (started: Backtest) => {
    setDialog(undefined);
    void client.invalidateQueries({ queryKey: ['auto-answer-readiness'] });
    client.setQueryData(['backtest', started.id], started);
    void client.invalidateQueries({ queryKey: ['backtests'] });
    void navigate({ to: '/results/backtest/$runId', params: { runId: started.id } });
    // The progress card says what happens now.
    requestAnimationFrame(() => document.getElementById('bt-progress')?.focus());
  };
  const onPage = (next: number) => {
    if (next > shownPage && rows.data?.next_before !== null && rows.data?.next_before !== undefined) {
      const at = rows.data.next_before;
      setCursors((seen) => ({ ...seen, [cursorKey(next)]: at }));
    }
    onSearch({ ...filter, ...sortedFilter, ...(next > 1 ? { page: next } : {}), ...(shownSortedPage > 1 ? { spage: shownSortedPage } : {}) });
  };
  const onSortedPage = (next: number) => {
    if (next > shownSortedPage && sorted.data?.next_before !== null && sorted.data?.next_before !== undefined) {
      const at = sorted.data.next_before;
      setCursors((seen) => ({ ...seen, [sortedKey(next)]: at }));
    }
    onSearch({ ...filter, ...sortedFilter, ...(shownPage > 1 ? { page: shownPage } : {}), ...(next > 1 ? { spage: next } : {}) });
  };
  if (me.data && !readsResults) {
    return <main className="settings-page bt-page"><section className="results-card results-state"><h2>{m.resultsLockedTitle}</h2><p>{m.resultsLockedHelp}</p></section></main>;
  }
  const list = runs.data;
  const waitsForKey = list?.first_run?.reason === 'own_key';
  const empty = list && list.items.length === 0 ? <NoRunCard state={noRun(list, offer)} isAdmin={access.isAdmin} waitsForKey={waitsForKey} onRun={() => setDialog('run')}
    onStarted={onStarted} onChanged={() => void offer.estimate.refetch()} /> : undefined;
  // The run of a link is not here (deleted, or another workspace's): one 404, one screen, told apart from a failed read.
  const gone = run.isError && isNotFound(run.error);
  return <>
    <BacktestReport run={run.data} runs={list?.items ?? []} access={access}
      loading={me.isPending || runs.isPending || (Boolean(chosen) && run.isPending) || (Boolean(empty) && access.isAdmin && offer.waiting)}
      failed={me.isError || runs.isError || (run.isError && !gone)} gone={gone}
      latest={<Link to="/results/backtest" className="button primary-action">{m.openLatest}</Link>} onRetry={() => { void runs.refetch(); void run.refetch(); }}
      timezone={timezone} meta={waitsForKey && list?.first_run ? m.importFinished(formatDate(list.first_run.import_finished_at, timezone)) : undefined}
      filter={filter} onFilter={(next) => onSearch({ ...next, ...sortedFilter })}
      sortedFilter={sortedFilter} onSortedFilter={(next) => onSearch({ ...filter, ...next, ...(shownPage > 1 ? { page: shownPage } : {}) })}
      sorted={sorted.data} sortedLoading={sorted.isPending} sortedFailed={sorted.isError} onSortedRetry={() => void sorted.refetch()}
      sortedPage={shownSortedPage} onSortedPage={onSortedPage} rows={rows.data} rowsLoading={rows.isPending} rowsFailed={rows.isError} onRowsRetry={() => void rows.refetch()}
      page={shownPage} onPage={onPage} links={links} changed={changed}
      autoAnswer={run.data && <AutoAnswerReplayCard run={run.data} timezone={timezone} readsRows={access.readsRows} isAdmin={access.isAdmin}
        readsSettings={can(me.data, 'ai_settings:read')} filter={links.filter} runLink={links.runLink} onCheck={() => setDialog('gate')} />}
      onRun={() => setDialog('run')} onRunAgain={() => setDialog('again')} onStop={() => stop.mutate()} stopping={stop.isPending} stopFailed={stop.isError} onDelete={() => setDialog('delete')} empty={empty} />
    {(dialog === 'run' || dialog === 'gate' || (dialog === 'again' && run.data)) && <BacktestDialog onClose={() => setDialog(undefined)} onStarted={onStarted}
      sampleOf={dialog === 'again' ? run.data : undefined} gate={dialog === 'gate'} timezone={timezone}
      openRun={(children) => <Link to="/results/backtest" onClick={() => setDialog(undefined)}>{children}</Link>}
      addProvider={<Link to="/settings/ai/$" params={{ _splat: '' }}>{m.addOwnProvider}</Link>} pickDrafts={<Link to="/settings/ai/$" params={{ _splat: '' }}>{m.pickDrafts}</Link>} />}
    {dialog === 'delete' && run.data && <DeleteBacktestDialog run={run.data} timezone={timezone} onClose={() => setDialog(undefined)}
      onDeleted={() => { setDialog(undefined); focusTitle.current = true; void navigate({ to: '/results/backtest' }); }} />}
  </>;
}

// BacktestRowRoute is /results/backtest/$runId/$conversationId: one row side by side, in the list's filters.
export function BacktestRowRoute({ runId, conversationId, search }: { runId: string; conversationId: string; search: BacktestSearch }) {
  const navigate = useNavigate();
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const readsText = can(me.data, 'messages:read');
  const { page: _page, spage: _spage, sorted: _sorted, need: _need, match: _match, ...asked } = search;
  const filter = procedureFilter(asked);
  const row = useQuery({ queryKey: ['backtest-row', runId, conversationId, filter.score ?? null, filter.cause ?? null, filter.tag ?? null, filter.auto_answer ?? null, filter.procedure ?? null, filter.handed_off ?? null],
    queryFn: () => backtestsApi.row(runId, conversationId, filter), enabled: readsText, retry: retryAnswered });
  const onStep = useCallback((next: string) => void navigate({ to: '/results/backtest/$runId/$conversationId', params: { runId, conversationId: next }, search }),
    [navigate, runId, search]);
  // A row no longer in the backtest (or a run deleted) is a 404, not a failed connection.
  const gone = row.isError && isNotFound(row.error);
  return <BacktestRowView row={row.data} loading={me.isPending || (readsText && row.isPending)} gone={gone} failed={row.isError && !gone} locked={Boolean(me.data) && !readsText}
    onRetry={() => void row.refetch()} timezone={me.data?.timezone ?? 'UTC'} onStep={onStep}
    back={(children, className) => <Link to="/results/backtest/$runId" params={{ runId }} search={search} hash="rows" className={className}>{children}</Link>} />;
}
