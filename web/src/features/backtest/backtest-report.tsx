import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { backtestCauses, backtestScores } from '../../api/backtests';
import type { Backtest, BacktestCause, BacktestFilter, BacktestRow, BacktestRowPage, BacktestScore, BacktestSortedFilter, BacktestSortedPage } from '../../api/backtests';
import { HelpTip } from '../../ui/help-tip';
import { LockIcon } from '../../ui/icons';
import { SkeletonLine } from '../../ui/skeleton';
import { formatDate, formatDateTime, formatDay } from '../../lib/format-date';
import { RowMenu } from '../settings/row-menu';
import { replayed, stopSentence } from './backtest-entry-messages';
import { backtestMessages as m } from './backtest-messages';
import { modelName, shares } from './backtest-format';
import type { Tally } from './backtest-format';
import { groupLive, isLive } from './backtest-data';
import { ByProcedure, ProcedureNotices } from './backtest-procedures';
import type { ChangedProcedure } from './backtest-procedures';
import { BeforeAndAfter, ModelSwitch, ModelsCompared, WaitingCard } from './backtest-compare';
import type { CompareLinks } from './backtest-compare';
import { CameIn, SortedList, SortingProgress, SortingTypes, sortingLive } from './backtest-sorting';
import type { SortingLinks } from './backtest-sorting';

// The report of one run: its state, the totals, the scores per tag, why drafts missed, and its conversations.
// Presentational: backtest-route.tsx reads and acts.

// The links a number, tag, cause or row opens, made by the route (they carry the run and its filters).
export interface BacktestLinks extends SortingLinks, CompareLinks {
  filter: (filter: BacktestFilter, children: ReactNode, className?: string) => ReactNode;
  row: (conversationId: string, children: ReactNode, className?: string) => ReactNode;
  run: (runId: string) => void;
  writeArticle: ReactNode;
  addProvider: ReactNode;
}

// What the person may do and read: Run, Stop and Delete need ai_settings:update; the rows conversations:read; the
// drafts' text messages:read.
export interface BacktestAccess { isAdmin: boolean; readsRows: boolean; readsText: boolean; writesArticles: boolean }

export interface BacktestReportProps {
  run?: Backtest;
  runs: Backtest[];
  loading: boolean;
  failed: boolean;
  // gone: the run asked for is not in this workspace (a 404); latest leads to the newest run.
  gone?: boolean;
  latest?: ReactNode;
  onRetry: () => void;
  timezone: string;
  access: BacktestAccess;
  filter: BacktestFilter;
  onFilter: (filter: BacktestFilter) => void;
  rows?: BacktestRowPage;
  rowsLoading: boolean;
  rowsFailed?: boolean;
  onRowsRetry?: () => void;
  page: number;
  onPage: (page: number) => void;
  links: BacktestLinks;
  // autoAnswer is "Auto-answer on replay" (#281), under Totals: what this run does for auto-answer.
  autoAnswer?: ReactNode;
  // changed: the procedures a try read that were edited since.
  changed?: ChangedProcedure[];
  onRun: () => void;
  // onRunAgain opens the dialog on the shown run's conversations.
  onRunAgain?: () => void;
  onStop: () => void;
  // stopping: a Stop is on its way (Stop is off meanwhile); stopFailed: it was refused or did not arrive.
  stopping?: boolean;
  stopFailed?: boolean;
  onDelete: () => void;
  // empty is the card of a workspace with no run yet (an offer, a block, the own key's Confirm).
  empty?: ReactNode;
  // meta is the header's line when there is no run to tell of (the import the Confirm waits on).
  meta?: string;
  // The sorted conversations: their filters (in the address), the page read and its state.
  sortedFilter?: BacktestSortedFilter;
  onSortedFilter?: (filter: BacktestSortedFilter) => void;
  sorted?: BacktestSortedPage;
  sortedLoading?: boolean;
  sortedFailed?: boolean;
  onSortedRetry?: () => void;
  sortedPage?: number;
  onSortedPage?: (page: number) => void;
}

export function ScoreMark({ score, large }: { score: BacktestScore; large?: boolean }) {
  return <span className={`bt-score${large ? ' bt-score-lg' : ''}`} data-score={score}>{m.score[score]}</span>;
}

export function ShareBar({ tally, small }: { tally: Tally; small?: boolean }) {
  const share = shares(tally);
  return <div className={`bt-bar${small ? ' bt-bar-sm' : ''}`} aria-hidden="true">
    {backtestScores.map((score) => share[score] > 0 && <i key={score} data-score={score} style={{ width: `${share[score]}%` }} />)}
  </div>;
}

// StateCard is a state the page is in, with its one next step.
export function StateCard({ title, help, foot, action, tip, warning, children, titleRef }: {
  title: string; help?: string; foot?: string; action?: ReactNode; tip?: string; warning?: boolean; children?: ReactNode; titleRef?: React.Ref<HTMLHeadingElement>;
}) {
  return <section className="results-card bt-state" aria-label={title}>
    <div className="bt-state-top"><div>
      {tip ? <div className="heading-with-tip"><h2 ref={titleRef} tabIndex={titleRef ? -1 : undefined}>{title}</h2><HelpTip label={title} text={tip} link={{ href: m.docs, label: m.learnMore }} /></div>
        : <h2 ref={titleRef} tabIndex={titleRef ? -1 : undefined}>{title}</h2>}
      {help && <p className={warning ? 'warning-note' : undefined} data-quiet="state">{help}</p>}
    </div></div>
    {children}
    {action && <div className="button-row">{action}</div>}
    {foot && <p className="results-muted">{foot}</p>}
  </section>;
}

function Progress({ run }: { run: Backtest }) {
  const { counts } = run;
  const done = replayed(counts);
  // The time each row took so far (its draft, its grade and the queue's wait), never a draft call alone.
  const elapsed = run.started_at ? (Date.now() - Date.parse(run.started_at)) / 1000 : 0;
  const each = done > 0 && elapsed > 0 ? elapsed / done : 30;
  const minutes = Math.ceil(((counts.sampled - done) * each) / 60);
  const spent = run.cost_micro_usd !== null ? m.usd(run.cost_micro_usd) : null;
  const estimate = run.estimate_micro_usd !== null ? m.usd(run.estimate_micro_usd) : null;
  const queued = run.state === 'queued';
  const title = queued ? m.queuedTitle : m.runningTitle(done, counts.sampled);
  return <section className="results-card bt-state" aria-labelledby="bt-progress">
    <div className="bt-state-top"><div role="status">
      <h2 id="bt-progress" tabIndex={-1}>{title}</h2>
      <p>{queued ? m.queuedHelp : m.runningHelp(minutes)}</p>
    </div></div>
    <div className="ai-bar" role="progressbar" aria-label={m.progress} aria-valuemin={0} aria-valuemax={counts.sampled} aria-valuenow={done}
      aria-valuetext={m.progressText(done, counts.sampled, counts.scored)}><i style={{ width: `${counts.sampled ? (done * 100) / counts.sampled : 0}%` }} /></div>
    <p className="results-muted">{queued ? m.queuedFoot(counts.sort_size, counts.sampled) : m.runningFoot(counts.scored, spent, estimate)}</p>
  </section>;
}

function Notices({ run, isAdmin, addProvider }: { run: Backtest; isAdmin: boolean; addProvider: ReactNode }) {
  const stop = stopSentence(run);
  const failed = run.state === 'failed';
  return <div className="results-notices">
    {stop && <div className={`results-notice${failed ? ' results-notice-danger' : ''}`} role={failed ? 'alert' : 'status'}>
      <p data-quiet="state"><strong>{stop.head}</strong> {stop.tail}</p>
      {failed && run.error_code === 'ai_allowance_reached' && isAdmin && addProvider}
    </div>}
    {/* A run that only sorts drafts nothing: no knowledge to tell of. */}
    {run.counts.sampled > 0 && <div className="results-notice"><p data-quiet="state"><strong>{run.knowledge === 'as_of_reply' ? m.knowledgeThen : m.knowledgeNow}</strong>
      {run.knowledge === 'as_of_reply' && m.leftOut(run.kb_left_out)}</p>
      <HelpTip label={run.knowledge === 'as_of_reply' ? m.knowledgeThen : m.knowledgeNow} text={run.knowledge === 'as_of_reply' ? m.knowledgeThenTip : m.knowledgeNowTip}
        link={{ href: m.docs, label: m.learnMore }} /></div>}
    {run.counts.removed > 0 && <div className="results-notice"><p data-quiet="state">{m.removed(run.counts.removed)}</p></div>}
  </div>;
}

function Totals({ run, links, readsRows }: { run: Backtest; links: BacktestLinks; readsRows: boolean }) {
  const share = shares(run.totals);
  const { counts } = run;
  const scored = counts.scored;
  const minutes = run.started_at && run.finished_at ? Math.max(1, Math.round((Date.parse(run.finished_at) - Date.parse(run.started_at)) / 60000)) : null;
  const same = run.draft.source === run.judge.source && run.draft.provider_id === run.judge.provider_id && run.draft.model === run.judge.model;
  return <section className="results-card bt-totals" aria-labelledby="bt-totals">
    <header><div className="heading-with-tip"><h2 id="bt-totals">{m.totalsTitle}</h2><HelpTip label={m.totalsTitle} text={m.totalsTip} link={{ href: m.docs, label: m.learnMore }} /></div>
      <a className="results-sublink" href={m.docs} target="_blank" rel="noopener">{m.learnMore}</a>
      {isLive(run) ? <span className="bt-so-far">{m.soFar(scored, counts.sampled)}</span>
        : run.state === 'finished' && counts.pending === 0 && counts.failed === 0 && counts.no_procedure === 0 ? <span className="bt-so-far">{m.replayed(scored)}</span>
          : <span className="bt-so-far">{m.scoredOf(scored, counts.sampled)}</span>}
    </header>
    <div className="bt-three">{backtestScores.map((score) => <div key={score}>
      <p className="results-cell-title"><ScoreMark score={score} /></p>
      {/* Nothing scored is "—"; a share of no draft is its number, never a link into an empty list. */}
      {scored === 0 ? <p className="bt-big">—</p> : readsRows && run.totals[score] > 0 ? links.filter({ score }, `${share[score]}%`, 'results-number') : <p className="bt-big">{share[score]}%</p>}
      <p className="results-muted">{m.drafts(run.totals[score])}</p>
    </div>)}</div>
    {scored > 0 && <ShareBar tally={run.totals} />}
    <dl className="bt-facts">
      {/* Nothing scored: what it spent until then, the number Settings and the agent tools give; "—" when it spent nothing. */}
      <div><dt>{m.cost}</dt><dd>{scored === 0 ? (run.cost_micro_usd ? m.usd(run.cost_micro_usd) : '—')
        : run.cost_micro_usd !== null ? m.usd(run.cost_micro_usd) : run.provider_cost !== null ? String(Number(run.provider_cost.toPrecision(3))) : '—'}
        {scored === 0 && Boolean(run.cost_micro_usd) && <small>{m.costSpentNoScore}</small>}
        {scored > 0 && <small>{run.cost_micro_usd !== null ? m.costEach(m.usd(run.cost_micro_usd / scored))
          : run.draft.source === 'server' || run.judge.source === 'server' ? m.costUnpriced : m.costOnKey}</small>}</dd></div>
      <div><dt>{m.time}</dt><dd>{run.seconds_per_draft !== null ? m.timeEach(run.seconds_per_draft) : '—'}{minutes !== null && run.state === 'finished' && <small>{m.timeRun(minutes)}</small>}</dd></div>
      <div><dt>{same ? m.model : m.models}</dt><dd>{modelName(run.draft.model)}<small>{same ? m.sameModel(run.draft.provider_label) : <>{m.scoredBy('')}{modelName(run.judge.model)}</>}</small></dd></div>
    </dl>
  </section>;
}

function ByTag({ run, links, readsRows }: { run: Backtest; links: BacktestLinks; readsRows: boolean }) {
  const [all, setAll] = useState(false);
  if (run.by_tag.length === 0) return null;
  const named = run.by_tag.filter((tag) => tag.tag_id !== null).sort((a, b) => b.replayed - a.replayed);
  const none = run.by_tag.find((tag) => tag.tag_id === null);
  const few = named.filter((tag) => tag.replayed < 5);
  const shown = [...(all ? named : named.filter((tag) => tag.replayed >= 5)), ...(none ? [none] : [])];
  return <section className="results-card bt-card" aria-labelledby="bt-tags">
    <header><div className="heading-with-tip"><h2 id="bt-tags">{m.byTag}</h2><HelpTip label={m.byTag} text={m.byTagTip} /></div></header>
    <table className="bt-table">
      <thead><tr><th scope="col">{m.tag}</th><th scope="col" className="n">{m.rowsHead.replayed}</th>
        {backtestScores.map((score) => <th key={score} scope="col" className={`n${score === 'close' ? '' : ' hide-sm'}`}>{m.score[score]}</th>)}
        <th scope="col" className="bar"><span className="sr-only">{m.share}</span></th></tr></thead>
      <tbody>{shown.map((tag) => {
        const share = shares(tag);
        const name = tag.tag_id === null ? m.noTag : tag.name;
        return <tr key={tag.tag_id ?? 'none'}>
          <th scope="row">{readsRows ? links.filter({ tag: tag.tag_id ?? 'none' }, name) : name}
            {/* Under 44 rem the Partly and Off columns go: their numbers stay under the tag. */}
            <span className="bt-tag-meta">{m.tagMeta(share.partly, share.off)}</span></th>
          <td className="n">{tag.replayed}</td>
          {backtestScores.map((score) => <td key={score} className={`n${score === 'close' ? '' : ' hide-sm'}`}>{share[score]}%</td>)}
          <td className="bar"><ShareBar tally={tag} small /></td>
        </tr>;
      })}</tbody>
    </table>
    {!all && few.length > 0 && <p className="results-muted"><button type="button" className="link-button" onClick={() => setAll(true)}>{m.fewTags(few.length)}</button></p>}
  </section>;
}

// ByType is the scores per ticket type the team set (a workspace with few tags still has groups), the By tag recipe.
function ByType({ run }: { run: Backtest }) {
  const [all, setAll] = useState(false);
  const named = run.by_type.filter((type) => type.type !== null).sort((a, b) => b.replayed - a.replayed);
  if (named.length === 0) return null;
  const none = run.by_type.find((type) => type.type === null);
  const few = named.filter((type) => type.replayed < 5);
  const shown = [...(all ? named : named.filter((type) => type.replayed >= 5)), ...(none ? [none] : [])];
  return <section className="results-card bt-card" aria-labelledby="bt-by-type">
    <header><div className="heading-with-tip"><h2 id="bt-by-type">{m.byType}</h2><HelpTip label={m.byType} text={m.byTypeTip} /></div></header>
    <table className="bt-table">
      <thead><tr><th scope="col">{m.typeHead}</th><th scope="col" className="n">{m.rowsHead.replayed}</th>
        {backtestScores.map((score) => <th key={score} scope="col" className={`n${score === 'close' ? '' : ' hide-sm'}`}>{m.score[score]}</th>)}
        <th scope="col" className="bar"><span className="sr-only">{m.share}</span></th></tr></thead>
      <tbody>{shown.map((type) => {
        const share = shares(type);
        return <tr key={type.type ?? 'none'}>
          <th scope="row">{type.type ?? m.noTypeRow}<span className="bt-tag-meta">{m.tagMeta(share.partly, share.off)}</span></th>
          <td className="n">{type.replayed}</td>
          {backtestScores.map((score) => <td key={score} className={`n${score === 'close' ? '' : ' hide-sm'}`}>{share[score]}%</td>)}
          <td className="bar"><ShareBar tally={type} small /></td>
        </tr>;
      })}</tbody>
    </table>
    {!all && few.length > 0 && <p className="results-muted"><button type="button" className="link-button" onClick={() => setAll(true)}>{m.fewTypesScored(few.length)}</button></p>}
  </section>;
}

function Causes({ run, links, readsRows, writesArticles }: { run: Backtest; links: BacktestLinks; readsRows: boolean; writesArticles: boolean }) {
  if (run.by_cause.length === 0) return null;
  const order = [...run.by_cause].sort((a, b) => b.count - a.count || backtestCauses.indexOf(a.cause) - backtestCauses.indexOf(b.cause));
  return <section className="results-card bt-card" aria-labelledby="bt-causes">
    <header><div className="heading-with-tip"><h2 id="bt-causes">{m.causesTitle}</h2><HelpTip label={m.causesTitle} text={m.causesTip} /></div>
      <span className="results-muted">{m.missed(run.totals.partly + run.totals.off)}</span></header>
    <ul className="bt-causes">{order.map((item) => <li key={item.cause}>
      <b>{item.count}</b>
      {readsRows ? links.filter({ cause: item.cause }, m.cause[item.cause]) : <span>{m.cause[item.cause]}</span>}
      {item.cause === 'missing_knowledge' && writesArticles ? links.writeArticle : <span />}
    </li>)}</ul>
  </section>;
}

// rowState says why a row has no score: not replayed yet, being scored, failed, or left when the run ended.
function rowState(row: BacktestRow, run: Backtest) {
  // A longer sentence squeezes the subject to a few letters on a phone.
  if (row.error_code === 'procedure_pick_failed') return m.procedures.failed;
  if (row.state === 'failed') return m.notScored(row.error_code ?? 'failed');
  if (!isLive(run)) return m.notReplayedStopped;
  return row.state === 'drafted' ? m.scoringRow : m.notReplayedYet;
}

function Rows(props: BacktestReportProps & { run: Backtest }) {
  const { run, filter, onFilter, rows, links, access } = props;
  const tags = run.by_tag.filter((tag) => tag.tag_id !== null);
  const untagged = run.by_tag.some((tag) => tag.tag_id === null);
  const chips: { key: keyof BacktestFilter; field: string; value: string }[] = [];
  if (filter.score) chips.push({ key: 'score', field: m.scoreFilter, value: m.score[filter.score] });
  if (filter.tag) chips.push({ key: 'tag', field: m.tag, value: filter.tag === 'none' ? m.noTag : tags.find((tag) => tag.tag_id === filter.tag)?.name ?? filter.tag });
  if (filter.cause) chips.push({ key: 'cause', field: m.why, value: m.cause[filter.cause] });
  if (filter.auto_answer) chips.push({ key: 'auto_answer', field: m.autoAnswer.chip, value: m.autoAnswer.part[filter.auto_answer] });
  const p = m.procedures;
  // What the list can be cut by: each procedure, and in a try what none fitted or none could be chosen for.
  const procedures = [...run.by_procedure.map((item) => ({ value: item.id, name: item.name })),
    ...(run.counts.no_procedure > 0 || filter.procedure === 'none' ? [{ value: 'none', name: p.none }] : []),
    ...(run.counts.pick_failed > 0 || filter.procedure === 'failed' ? [{ value: 'failed', name: p.failed }] : [])];
  if (filter.procedure) chips.push({ key: 'procedure', field: p.head, value: procedures.find((item) => item.value === filter.procedure)?.name ?? filter.procedure });
  if (filter.handed_off) chips.push({ key: 'handed_off', field: p.handedChip, value: p.yes });
  const without = (key: keyof BacktestFilter) => { const next = { ...filter }; delete next[key]; return next; };
  // All counts every row the list holds, those not scored (stopped, failed) included.
  const total = run.counts.drafted + run.counts.failed + run.counts.pending + run.counts.no_procedure;
  const from = rows && rows.items.length > 0 ? (props.page - 1) * 50 + 1 : 0;
  const cells = (row: BacktestRow) => <>
    <span className="bt-row-title"><strong>{row.subject}</strong><span>{[row.number !== null ? `#${row.number}` : '', ...row.tags.map((tag) => tag.name)].filter(Boolean).join(' · ')}</span></span>
    {row.score ? <ScoreMark score={row.score} /> : <span className="bt-score" data-score="none">{row.state === 'no_procedure' ? m.procedures.none : rowState(row, run)}</span>}
    <span className="bt-row-cause">{row.cause ? m.cause[row.cause] : ''}</span>
    {/* Its label shows where the rows stack (no column head says what it is). */}
    <span className="bt-row-sim">{row.similarity !== null && <><span className="bt-sim-label">{m.rowsHead.match} </span>{Math.round(row.similarity * 100)}%</>}</span>
    <time dateTime={row.replay_at}>{formatDay(row.replay_at, props.timezone)}</time>
  </>;
  return <section className="results-card bt-card" id="rows" aria-labelledby="bt-rows">
    <header><h2 id="bt-rows">{m.rowsTitle}</h2>
      {access.readsRows && !access.readsText && <span className="results-muted bt-locked"><LockIcon />{m.rowsLockedText}</span>}</header>
    {!access.readsRows ? <p className="bt-empty bt-locked"><span><LockIcon /> {m.rowsLocked}</span></p> : <>
      <div className="bt-filters">
        <div className="results-windows" role="group" aria-label={m.scoreFilter}>
          <button type="button" aria-pressed={!filter.score} onClick={() => onFilter(without('score'))}>{m.all} {total}</button>
          {backtestScores.map((score) => <button key={score} type="button" aria-pressed={filter.score === score}
            onClick={() => onFilter({ ...filter, score })}>{m.score[score]} {run.totals[score]}</button>)}
        </div>
        {procedures.length >= 2 && <label>{p.head} <select value={filter.procedure ?? ''} onChange={(event) => onFilter(event.target.value ? { ...filter, procedure: event.target.value } : without('procedure'))}>
          <option value="">{p.any}</option>{procedures.map((item) => <option key={item.value} value={item.value}>{item.name}</option>)}</select></label>}
        {tags.length + (untagged ? 1 : 0) >= 2 && <label>{m.tag} <select value={filter.tag ?? ''} onChange={(event) => onFilter(event.target.value ? { ...filter, tag: event.target.value } : without('tag'))}>
          <option value="">{m.anyTag}</option>{tags.map((tag) => <option key={tag.tag_id} value={tag.tag_id ?? ''}>{tag.name}</option>)}
          {untagged && <option value="none">{m.noTag}</option>}</select></label>}
        {run.by_cause.length >= 2 && <label>{m.why} <select value={filter.cause ?? ''} onChange={(event) => onFilter(event.target.value ? { ...filter, cause: event.target.value as BacktestCause } : without('cause'))}>
          <option value="">{m.anyReason}</option>{backtestCauses.filter((cause) => run.by_cause.some((item) => item.cause === cause)).map((cause) => <option key={cause} value={cause}>{m.cause[cause]}</option>)}</select></label>}
      </div>
      {chips.length > 0 && <div className="filter-chips"><ul aria-label={m.activeFilters}>{chips.map((chip) => <li key={chip.key}>
        <span className="chip-field">{chip.field}</span> <span className="chip-value">{chip.value}</span>
        <button type="button" className="chip-remove" aria-label={m.remove(`${chip.field}: ${chip.value}`)} onClick={() => onFilter(without(chip.key))}>×</button></li>)}</ul>
        <button type="button" className="link-button chips-clear" onClick={() => onFilter({})}>{m.clearFilters}</button></div>}
      {props.rowsFailed && !rows ? <div className="bt-empty" role="alert"><p className="error-copy">{m.loadFailed}</p><button type="button" onClick={props.onRowsRetry}>{m.retry}</button></div>
        : props.rowsLoading && !rows ? <div className="bt-skeleton"><SkeletonLine width="70%" /><SkeletonLine width="55%" /><SkeletonLine width="62%" /></div>
          : rows && rows.items.length === 0 ? <div className="bt-empty"><p>{chips.length > 0 ? m.noMatch : m.noRows}</p>
            {chips.length > 0 && <button type="button" onClick={() => onFilter({})}>{m.clearFilters}</button>}</div>
            : rows && <>
              <div className="bt-rows-head" aria-hidden="true"><span>{m.rowsHead.conversation}</span><span>{m.rowsHead.score}</span><span>{m.rowsHead.why}</span><span>{m.rowsHead.match}</span><span>{m.rowsHead.replayed}</span></div>
              {/* Without messages:read a row is plain text: its side by side would be a locked page. */}
              <ul className="bt-rows">{rows.items.map((row) => <li key={row.conversation_id} className="bt-row">
                {access.readsText ? links.row(row.conversation_id, cells(row)) : <div>{cells(row)}</div>}</li>)}</ul>
              {(props.page > 1 || rows.next_before !== null) && <nav className="pagination" aria-label={m.rowsTitle}>
                <span>{m.pages(from, from + rows.items.length - 1, rows.total)}</span>
                <button type="button" className="icon-button" aria-label={m.previous} disabled={props.page <= 1} onClick={() => props.onPage(props.page - 1)}>‹</button>
                <button type="button" className="icon-button" aria-label={m.next} disabled={rows.next_before === null} onClick={() => props.onPage(props.page + 1)}>›</button>
              </nav>}
            </>}
    </>}
  </section>;
}

// groups gathers runs by comparison, each in the order its models run.
function groups(runs: Backtest[]): Backtest[][] {
  const byGroup = new Map<string, Backtest[]>();
  for (const item of runs) byGroup.set(item.group_id, [...(byGroup.get(item.group_id) ?? []), item]);
  return [...byGroup.values()].map((group) => group.sort((a, b) => a.group_position - b.group_position));
}

// pickerOptions labels one option per comparison, with its time; two that read the same to the minute get their seconds.
function pickerOptions(runs: Backtest[], timezone: string) {
  const label = (group: Backtest[], seconds: boolean) => {
    const when = formatDateTime(group[0].created_at, timezone, { seconds });
    return m.runOption(group[0].purpose === 'procedures' ? `${when} · ${m.procedures.runs}` : when, group[0].counts.sampled,
      group.length > 1 ? m.modelsCount(group.length) : group[0].draft.model);
  };
  const all = groups(runs);
  const plain = all.map((group) => label(group, false));
  return all.map((group, index) => ({ id: group[0].id, label: plain.filter((text) => text === plain[index]).length > 1 ? label(group, true) : plain[index] }));
}

// waiting counts the models of the run's comparison still waiting.
const waiting = (run: Backtest) => run.group.filter((entry) => entry.state === 'waiting').length;

export function BacktestReport(props: BacktestReportProps) {
  const { run, runs, access } = props;
  const isAdmin = access.isAdmin;
  // Stop goes away with the run it stopped: the focus it held moves to the next step, Run again.
  const runLive = groupLive(run);
  const wasLive = useRef(runLive);
  useEffect(() => {
    if (wasLive.current && !runLive && (document.activeElement === null || document.activeElement === document.body)) document.getElementById('bt-run-again')?.focus();
    wasLive.current = runLive;
  }, [runLive]);
  // A try of procedures has no models to compare and no run again: it starts from Procedures.
  const trial = run?.purpose === 'procedures';
  // Not found is not a failed connection: Try again would find nothing; the next step is the newest run.
  const header = <header className="results-header">
    <div className="results-title">
      <h1 id="bt-title" tabIndex={-1}>{trial ? m.procedures.title : m.title}</h1>
      {!trial && <p>{m.lead}</p>}
      {!props.gone && !props.failed && <p className="results-muted">{run ? <span>{m.ranBy(formatDate(run.created_at, props.timezone), run.trigger === 'import' ? null : run.requested_by?.name ?? null)} · </span>
        : props.meta ? <span>{props.meta} · </span> : null}<span>{m.timesIn(props.timezone)}</span></p>}
    </div>
    {run && isAdmin && !props.gone && (runLive ? <div className="bt-actions"><button type="button" onClick={props.onStop} disabled={props.stopping} aria-describedby={waiting(run) > 0 ? 'bt-stop-also' : undefined}>{m.stop}</button>
      {props.stopFailed && <p role="alert" className="error-copy bt-stop-note">{m.stopFailed}</p>}
      {waiting(run) > 0 && <p id="bt-stop-also" className="results-muted bt-stop-note" data-quiet="consequence">{m.stopAlso(waiting(run))}</p>}</div>
      : <div className="bt-actions">
        {groups(runs).length >= 2 && <><label className="sr-only" htmlFor="bt-run-pick">{m.runPick}</label>
          <select id="bt-run-pick" value={groups(runs).find((group) => group.some((item) => item.group_id === run.group_id))?.[0].id ?? run.id}
            onChange={(event) => props.links.run(event.target.value)}>
            {pickerOptions(runs, props.timezone).map((option) => <option key={option.id} value={option.id}>{option.label}</option>)}</select></>}
        {/* A run that replayed nothing has no conversations to run again on: the next step is a new backtest. */}
        {replayed(run.counts) > 0 && !trial && props.onRunAgain ? <button id="bt-run-again" type="button" onClick={props.onRunAgain}>{m.runAgain}</button>
          : <button id="bt-run-again" type="button" onClick={props.onRun}>{m.runBacktest}</button>}
        <RowMenu label={m.more} items={[{ key: 'new', label: m.newBacktest, onSelect: props.onRun }, { key: 'delete', label: m.delete, danger: true, onSelect: props.onDelete }]} />
      </div>)}
  </header>;
  if (props.gone) {
    return <main className="settings-page bt-page">{header}<section className="results-card results-state" role="alert"><h2>{m.runGone}</h2><p>{m.runGoneHelp}</p>
      {props.latest}</section></main>;
  }
  if (props.failed) {
    return <main className="settings-page bt-page">{header}<section className="results-card results-state" role="alert"><h2>{m.loadFailed}</h2><p>{m.loadFailedHelp}</p>
      <button type="button" onClick={props.onRetry}>{m.retry}</button></section></main>;
  }
  if (props.loading) {
    return <main className="settings-page bt-page" aria-busy="true">{header}
      <div className="bt-skeleton results-card"><p role="status" className="sr-only">{m.loading}</p><SkeletonLine width="40%" /><SkeletonLine width="90%" /><SkeletonLine width="70%" /></div></main>;
  }
  if (!run) return <main className="settings-page bt-page">{header}{props.empty}</main>;
  const adminNote = !isAdmin && <p className="results-muted">{m.adminRuns}</p>;
  const s = run.sorting;
  const cameIn = s && <CameIn sorting={s} links={props.links} readsRows={access.readsRows} fromDay={s.from_run ? formatDay(s.from_run.created_at, props.timezone) : undefined} />;
  if (run.state === 'waiting') {
    return <main className="settings-page bt-page">{header}
      <ModelSwitch run={run} links={props.links} />
      <WaitingCard run={run} />
      <ModelsCompared run={run} readsRows={access.readsRows} tagLink={(tag, children) => props.links.filter({ tag }, children)} />
      {adminNote}</main>;
  }
  const sortedList = s && <SortedList sorting={s} readsRows={access.readsRows} filter={props.sortedFilter ?? {}} onFilter={props.onSortedFilter ?? (() => {})}
    page={props.sorted} loading={props.sortedLoading ?? false} failed={props.sortedFailed ?? false} onRetry={props.onSortedRetry ?? (() => {})}
    pageNumber={props.sortedPage ?? 1} onPage={props.onSortedPage ?? (() => {})} links={props.links} />;
  if (run.state === 'not_enough_replies') {
    // Too few replies: it sorted the inbox instead, and the sorting by ticket types comes first.
    return <main className="settings-page bt-page">{header}
      <StateCard title={m.notEnoughTitle} help={m.notEnoughHelp(run.replies.with_reply, run.replies.resolved)} foot={m.notEnoughFoot(20)} tip={m.notEnoughTip} />
      {s && <SortingTypes sorting={s} links={props.links} readsRows={access.readsRows} featured />}
      {cameIn}
      {sortedList}
      {adminNote}</main>;
  }
  // A run that sorts only, or stopped while it sorted, has no score to show.
  const replays = run.counts.sampled > 0 && !(s?.state === 'failed' && run.counts.scored === 0);
  return <main className="settings-page bt-page">
    {header}
    <ModelSwitch run={run} links={props.links} />
    {isLive(run) && (sortingLive(s) ? <SortingProgress run={run} /> : <Progress run={run} />)}
    <Notices run={run} isAdmin={isAdmin} addProvider={props.links.addProvider} />
    <ProcedureNotices run={run} changed={props.changed ?? []} />
    {/* A comparison or a run again sorted once: the sorting shown is an earlier run's. */}
    {s?.from_run && <div className="results-notices"><div className="results-notice"><p data-quiet="state">{run.sample_of_run_id !== null
      ? <><strong>{m.sortingFrom(formatDay(s.from_run.created_at, props.timezone))}</strong>{m.sortingFromTail}</> : m.sortedOnceGroup}</p></div></div>}
    <BeforeAndAfter run={run} timezone={props.timezone} links={props.links} />
    <ModelsCompared run={run} readsRows={access.readsRows} tagLink={(tag, children) => props.links.filter({ tag }, children)} />
    {replays && (run.counts.scored > 0 || !isLive(run)) && <>
      {trial && <ByProcedure run={run} links={props.links} readsRows={access.readsRows} />}
      <Totals run={run} links={props.links} readsRows={access.readsRows} />
      {!trial && <>
        {props.autoAnswer}
        <ByTag run={run} links={props.links} readsRows={access.readsRows} />
        <ByType run={run} />
        <ByProcedure run={run} links={props.links} readsRows={access.readsRows} />
      </>}
      <Causes run={run} links={props.links} readsRows={access.readsRows} writesArticles={access.writesArticles} />
      <Rows {...props} run={run} />
    </>}
    {cameIn}
    {s && (s.state === 'done' || s.state === 'failed') && <SortingTypes sorting={s} links={props.links} readsRows={access.readsRows} />}
    {sortedList}
    {adminNote}
    <footer className="results-footer"><a href={m.docs} target="_blank" rel="noopener">{m.footHow}</a> · <span>{m.footSafe}</span></footer>
  </main>;
}
