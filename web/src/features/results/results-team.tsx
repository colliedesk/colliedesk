import { useCallback, useEffect, useId, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import type { ReportRow, ResultsReport, TagReport } from '../../api/results';
import { reportCSV } from '../../api/results';
import { HelpTip } from '../../ui/help-tip';
import { DownloadIcon } from '../../ui/icons';
import { SkeletonLine } from '../../ui/skeleton';
import { panelID, tabID, Tabs } from '../../ui/tabs';
import { day } from './results-dates';
import { formatDay } from './results-help-center';
import { formatDuration, minSample } from './results-format';
import { resultsMessages } from './results-messages';
import { checkDays, presetDays, presetOf, teamPresets, teamRange } from './results-team-period';
import type { DaysError, TeamDays, TeamPreset } from './results-team-period';

const m = resultsMessages;
const t = resultsMessages.team;
const s = resultsMessages.satisfaction;

// ReportLink opens the inbox on the conversations one count holds (GET /conversations?report=…), in any status.
export type ReportLink = (props: { report: string; className: string; children: ReactNode }) => ReactNode;

export interface ResultsTeamProps {
  // report is the period's totals and team members; while other days load it is the last ones shown (busy).
  report?: ResultsReport;
  busy?: boolean;
  failed?: boolean;
  onRetry: () => void;
  // tags is the By tag tab, its own call: it loads, fails and is tried again without touching the rest.
  tags?: TagReport;
  tagsBusy?: boolean;
  tagsFailed?: boolean;
  onRetryTags: () => void;
  days: TeamDays;
  onDays: (days: TeamDays) => void;
  // today is the day it is in the workspace's timezone (YYYY-MM-DD): the presets and the latest To.
  today: string;
  workspaceTimezone: string;
  viewerTimezone: string;
  link: ReportLink;
  // connect opens Settings → Channels, for a person who may connect one (the empty state's next step).
  connect?: ReactNode;
  // daysRefused is the server's sentence when it refused the custom days.
  daysRefused?: string;
}

type Tab = 'agent' | 'tag';
type SortKey = 'name' | 'created' | 'frt' | 'frt90' | 'waiting' | 'resolved' | 'ttr' | 'ttr90';
type Sort = { key: SortKey; dir: 'asc' | 'desc' };
const durationKeys = new Set<SortKey>(['frt', 'frt90', 'ttr', 'ttr90']);
const firstSort: Sort = { key: 'created', dir: 'desc' };

// The value a column sorts by; null for a time worked out from too few conversations.
function valueOf(row: ReportRow, key: SortKey): number | null {
  switch (key) {
    case 'frt': return row.first_response.median_seconds;
    case 'frt90': return row.first_response.p90_seconds;
    case 'ttr': return row.resolution.median_seconds;
    case 'ttr90': return row.resolution.p90_seconds;
    case 'created': case 'waiting': case 'resolved': return row[key];
    default: return null;
  }
}
const nameOf = (row: ReportRow) => ('agent' in row ? row.agent?.name : row.tag?.name) ?? '';
const isRest = (row: ReportRow) => ('agent' in row ? row.agent === null : row.tag === null);

// sortRows orders the rows by one column: a time without a value always last, Unassigned and No tag after everyone.
export function sortRows<R extends ReportRow>(rows: R[], sort: Sort): R[] {
  const byName = (a: R, b: R) => nameOf(a).localeCompare(nameOf(b));
  const main = rows.filter((row) => !isRest(row)).sort((a, b) => {
    if (sort.key === 'name') return sort.dir === 'asc' ? byName(a, b) : byName(b, a);
    const x = valueOf(a, sort.key);
    const y = valueOf(b, sort.key);
    if (x === null && y === null) return byName(a, b);
    if (x === null) return 1;
    if (y === null) return -1;
    return (sort.dir === 'desc' ? y - x : x - y) || byName(a, b);
  });
  return [...main, ...rows.filter(isRest)];
}

function sortedSays(sort: Sort): string {
  const d = t.directions;
  const direction = sort.key === 'name' ? (sort.dir === 'asc' ? d.az : d.za)
    : durationKeys.has(sort.key) ? (sort.dir === 'desc' ? d.slowest : d.fastest) : (sort.dir === 'desc' ? d.most : d.fewest);
  return t.sorted(t.columnNames[sort.key], direction);
}

// useEdges measures a strip that slides sideways, as ui/tabs.tsx measures its tabs: whether columns hide past either
// edge (the edge fades) and whether it overflows at all (only then is it a stop in the Tab order).
function useEdges(ref: RefObject<HTMLDivElement | null>, shape: string) {
  const [edges, setEdges] = useState({ start: false, end: false, over: false });
  const measure = useCallback(() => {
    const strip = ref.current;
    if (!strip) return;
    const next = { start: strip.scrollLeft > 1, end: strip.scrollLeft + strip.clientWidth < strip.scrollWidth - 1, over: strip.scrollWidth > strip.clientWidth + 1 };
    setEdges((now) => (now.start === next.start && now.end === next.end && now.over === next.over ? now : next));
  }, [ref]);
  useEffect(() => {
    const strip = ref.current;
    if (!strip) return undefined;
    measure();
    const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(measure);
    observer?.observe(strip);
    const table = strip.firstElementChild;
    if (table) observer?.observe(table);
    return () => observer?.disconnect();
  }, [ref, measure, shape]);
  return { edges, measure };
}

const dash = (sr: string) => <><span className="results-dash" aria-hidden="true">–</span><span className="sr-only">{sr}</span></>;

// A time of a row: the value, a dash when nothing counts, or what it still needs below 5.
function timeCell(value: number | null, n: number, what: string) {
  if (value !== null) return formatDuration(value);
  if (n === 0) return dash(t.noValue);
  return <><span className="results-needs" aria-hidden="true">{s.needsShort}</span><span className="sr-only">{s.needsLong(n, what)}</span></>;
}

// ResultsTeam is the Team report card at the top of Reports: a period of whole days, four totals, then a table per team
// member or per tag. Every count opens its conversations; the CSV holds the same numbers with every tag.
export function ResultsTeam(props: ResultsTeamProps) {
  const { report, busy = false, failed = false, onRetry, tags, tagsBusy = false, tagsFailed = false, onRetryTags, days, onDays, today, workspaceTimezone, viewerTimezone, link, connect, daysRefused } = props;
  const preset = presetOf(days, today);
  // customOpen is the person picking Custom days…; days that are no preset show as Custom by themselves.
  const [customOpen, setCustomOpen] = useState(false);
  const [draft, setDraft] = useState<TeamDays>(days);
  const [invalid, setInvalid] = useState<DaysError>();
  const [tab, setTab] = useState<Tab>('agent');
  const [sort, setSort] = useState<Sort>(firstSort);
  const [sortedText, setSortedText] = useState('');
  const errorID = useId();
  const custom = customOpen || preset === undefined;
  // Days opened from elsewhere (Back from the inbox, Show 30 days) fill the custom fields anew.
  useEffect(() => {
    setDraft({ from: days.from, to: days.to });
    setInvalid(undefined);
  }, [days.from, days.to]);

  const choose = (value: string) => {
    if (value === 'custom') {
      setCustomOpen(true);
      setDraft(days);
      return;
    }
    setCustomOpen(false);
    setInvalid(undefined);
    onDays(presetDays(value as TeamPreset, today));
  };
  const show = () => {
    const wrong = checkDays(draft.from, draft.to, today);
    setInvalid(wrong);
    if (!wrong) onDays({ from: draft.from, to: draft.to });
  };
  const errorText = invalid
    ? invalid.kind === 'empty' ? t.err.empty : invalid.kind === 'order' ? t.err.order : invalid.kind === 'future' ? t.err.future(formatDay(today)) : 'days' in invalid ? t.err.long(invalid.days) : t.err.empty
    : daysRefused;
  const errorField = invalid?.field ?? (daysRefused ? 'to' : undefined);

  const ready = report?.ready === true;
  const range = teamRange(days.from, days.to);
  const options = teamPresets.map((id) => {
    const span = presetDays(id, today);
    return <option key={id} value={id}>{t.presetOption(t.preset[id], teamRange(span.from, span.to))}</option>;
  });
  const time = report?.updated_at ? new Intl.DateTimeFormat('en', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: safeZone(viewerTimezone) }).format(new Date(report.updated_at)) : undefined;
  const head = <header className="results-team-head">
    <div className="results-team-title">
      <div className="heading-with-tip"><h2 id="results-team">{t.heading}</h2><HelpTip label={t.heading} text={t.how} link={{ href: t.learnMoreURL, label: t.learnMore }} /></div>
      {(time && ready) || workspaceTimezone !== viewerTimezone ? <p className="results-muted">{time && ready && <span>{t.updated(time)}</span>}
        {workspaceTimezone !== viewerTimezone && <span>{t.days(workspaceTimezone)}</span>}</p> : null}
    </div>
    <div className="results-team-actions">
      <label className="sr-only" htmlFor={`${errorID}-period`}>{t.periodLabel}</label>
      <select id={`${errorID}-period`} className="results-team-period" value={custom ? 'custom' : preset} onChange={(event) => choose(event.target.value)}>
        {options}<option value="custom">{custom ? t.customOn(range) : t.custom}</option>
      </select>
      {ready && <a className="button" href={reportCSV(days.from, days.to)} download><DownloadIcon />{t.download}</a>}
    </div>
  </header>;
  const customRow = custom && <fieldset className="results-team-custom">
    <legend className="sr-only">{t.customLegend}</legend>
    {(['from', 'to'] as const).map((field) => <label key={field}>{t[field]}
      <input type="date" value={draft[field]} max={today} aria-invalid={errorField === field || undefined} aria-describedby={errorField === field ? errorID : undefined}
        onChange={(event) => setDraft({ ...draft, [field]: event.target.value })} onKeyDown={(event) => { if (event.key === 'Enter') show(); }} /></label>)}
    {errorText && <p className="error-copy" id={errorID} role="alert">{errorText}</p>}
    <button type="button" onClick={show}>{t.show}</button>
  </fieldset>;
  // The tags shown are their own period's: while other days load they are the last ones (busy), or none yet.
  const tagsReady = tags?.ready === true ? tags : undefined;
  const tagsStale = tagsBusy || (tagsReady !== undefined && report !== undefined && (tagsReady.from !== report.from || tagsReady.to !== report.to));
  const cardBusy = busy || (tab === 'tag' && tagsReady !== undefined && tagsStale);
  const card = (body: ReactNode) => <section className="results-card results-team" aria-labelledby="results-team" aria-busy={cardBusy || undefined}>{head}{customRow}{body}</section>;

  if (failed && !report) {
    return card(<div className="results-team-state" role="alert"><h3>{t.failed}</h3><p>{t.failedBody}</p>
      <button type="button" onClick={onRetry}>{m.tryAgain}</button></div>);
  }
  if (!report) {
    return card(<>
      <div className="results-team-totals results-team-skeleton" aria-hidden="true">{[0, 1, 2, 3].map((n) => <div key={n}><SkeletonLine width="60%" />
        <span className="results-team-skeleton-big"><SkeletonLine width="45%" /></span><SkeletonLine width="70%" /></div>)}</div>
      <div className="results-team-skeleton" aria-hidden="true">{[90, 76, 84, 70, 80].map((width) => <SkeletonLine key={width} width={`${width}%`} />)}</div>
      <p role="status" className="sr-only">{t.loading}</p>
    </>);
  }
  if (!report.ready) {
    return card(<div className="results-team-state" role="status"><h3>{t.backfill}</h3><p>{t.backfillBody}</p><p className="results-muted">{t.backfillAuto}</p></div>);
  }
  const { total } = report;
  if (total.created === 0 && total.resolved === 0) {
    const next = preset === '30d' ? presetDays('last', today) : presetDays('30d', today);
    return card(<div className="results-team-state"><h3>{t.empty}</h3><p>{t.emptyBody(formatDay(report.from), formatDay(report.to))}</p>
      <div className="button-row"><button type="button" onClick={() => { setCustomOpen(false); onDays(next); }}>{preset === '30d' ? t.showLastMonth : t.show30}</button>{connect}</div></div>);
  }
  const opener = (from: string, to: string) => (metric: string, children: ReactNode, className = 'results-sublink', who = '') =>
    link({ report: `${metric}:${from}:${to}${who}`, className, children });
  const open = opener(report.from, report.to);
  const historyFrom = Date.parse(report.resolved_from) > Date.parse(report.starts_at)
    ? <p className="results-notice" data-quiet="state">{t.historyFrom(day(report.resolved_from, workspaceTimezone))}</p> : null;
  const none = <p className="results-value"><span aria-hidden="true">–</span><span className="sr-only">{m.noValue}</span></p>;
  const totals = <div className="results-team-totals">
    <div><p className="results-cell-title">{t.created}<HelpTip label={t.created} text={t.createdHow} /></p>
      {open('created', String(total.created), 'results-number')}<p className="results-muted">{t.createdDetail}</p></div>
    <div><p className="results-cell-title">{t.frt}<HelpTip label={t.frt} text={t.frtHow} /></p>
      {total.first_response.median_seconds !== null ? <>{open('answered', formatDuration(total.first_response.median_seconds), 'results-number')}
        {total.first_response.p90_seconds !== null && <p className="results-muted">{m.firstResponse.p90(formatDuration(total.first_response.p90_seconds))}</p>}</>
        : <>{none}<p className="results-muted">{m.needs(minSample, t.answeredWhat.short)}{open('answered', m.soFar(total.answered))}</p></>}
      <p className="results-muted">{open('answered', m.firstResponse.answered(total.answered))} · {open('waiting', m.firstResponse.waiting(total.waiting))}</p></div>
    <div><p className="results-cell-title">{t.resolved}<HelpTip label={t.resolved} text={t.resolvedHow} /></p>
      {open('resolved', String(total.resolved), 'results-number')}<p className="results-muted">{t.resolvedDetail}</p></div>
    <div><p className="results-cell-title">{t.ttr}<HelpTip label={t.ttr} text={t.ttrHow} /></p>
      {total.resolution.median_seconds !== null ? <>{open('resolved', formatDuration(total.resolution.median_seconds), 'results-number')}
        {total.resolution.p90_seconds !== null && <p className="results-muted">{m.firstResponse.p90(formatDuration(total.resolution.p90_seconds))}</p>}</>
        : <>{none}<p className="results-muted">{m.needs(minSample, t.resolvedWhat.short)}{open('resolved', m.soFar(total.resolved))}</p></>}
      <p className="results-muted">{t.ttrDetail(total.resolved)}</p></div>
  </div>;

  const agentCount = report.by_agent.filter((row) => row.agent !== null).length;
  const namedTags = tagsReady ? tagsReady.by_tag.filter((row) => row.tag !== null).length : 0;
  const pick = (key: SortKey) => {
    const next: Sort = sort.key === key ? { key, dir: sort.dir === 'desc' ? 'asc' : 'desc' } : { key, dir: key === 'name' ? 'asc' : 'desc' };
    setSort(next);
    setSortedText(sortedSays(next));
  };
  return card(<>
    {historyFrom}
    {totals}
    <div className="results-team-bar">
      <Tabs label={t.rows} prefix="results-team" value={tab} onChange={(id) => setTab(id)}
        tabs={[{ id: 'agent', label: t.byAgent, count: agentCount }, { id: 'tag', label: t.byTag, count: tagsReady?.tags_total }]} />
      <label className="results-team-sort">{t.sort}
        <select aria-label={t.sortLabel} value={sort.key in t.sortOptions ? sort.key : 'created'} onChange={(event) => pick(event.target.value as SortKey)}>
          {Object.entries(t.sortOptions).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
        </select></label>
    </div>
    {tab === 'agent' ? <>
      <TeamTable kind="agent" rows={report.by_agent} sort={sort} onSort={pick} range={range} open={open} />
      <p className="results-team-foot results-muted">{t.agentFoot}</p>
    </> : tagsReady ? <>
      <TeamTable kind="tag" rows={tagsReady.by_tag} sort={sort} onSort={pick} range={teamRange(tagsReady.from, tagsReady.to)} open={opener(tagsReady.from, tagsReady.to)} />
      <p className="results-team-foot results-muted"><span>{t.tagFoot}</span>
        {tagsReady.tags_total > namedTags && <span>{t.tagsShown(namedTags, tagsReady.tags_total)}<a className="results-sublink" href={reportCSV(tagsReady.from, tagsReady.to)} download>{t.allInCSV}</a></span>}</p>
    </> : <div className="results-team-tag-state" id={panelID('results-team', 'tag')} role="tabpanel" aria-labelledby={tabID('results-team', 'tag')}>
      {tagsFailed ? <div className="results-team-state" role="alert"><h3>{t.tagsFailed}</h3><p>{t.failedBody}</p>
        <button type="button" onClick={onRetryTags}>{m.tryAgain}</button></div>
        : <><div className="results-team-skeleton" aria-hidden="true">{[90, 76, 84, 70, 80].map((width) => <SkeletonLine key={width} width={`${width}%`} />)}</div>
          <p role="status" className="sr-only">{t.tagsLoading}</p></>}
    </div>}
    <p className="sr-only" role="status">{sortedText}</p>
  </>);
}

const safeZone = (zone: string) => {
  try {
    new Intl.DateTimeFormat('en', { timeZone: zone });
    return zone;
  } catch {
    return 'UTC';
  }
};

interface Column { key: SortKey; label: string; narrow: string; count?: boolean; gap?: boolean }
const columns: Column[] = [
  { key: 'created', label: t.created, narrow: t.created, count: true },
  { key: 'frt', label: t.median, narrow: t.frt, gap: true },
  { key: 'frt90', label: t.p90, narrow: t.p90Narrow },
  { key: 'waiting', label: t.waiting, narrow: t.waiting, count: true },
  { key: 'resolved', label: t.resolved, narrow: t.resolved, count: true, gap: true },
  { key: 'ttr', label: t.median, narrow: t.ttr },
  { key: 'ttr90', label: t.p90, narrow: t.p90Narrow },
];

interface TeamTableProps {
  kind: Tab;
  rows: ReportRow[];
  sort: Sort;
  onSort: (key: SortKey) => void;
  range: string;
  open: (metric: string, children: ReactNode, className?: string, who?: string) => ReactNode;
}

function TeamTable({ kind, rows, sort, onSort, range, open }: TeamTableProps) {
  const strip = useRef<HTMLDivElement>(null);
  const { edges, measure } = useEdges(strip, `${kind}:${rows.length}`);
  const mark = (key: SortKey) => (sort.key === key ? (sort.dir === 'desc' ? '↓' : '↑') : '');
  const ariaSort = (key: SortKey) => (sort.key === key ? (sort.dir === 'desc' ? 'descending' : 'ascending') : undefined);
  const head = (column: Column, rowSpan?: number) => <th key={column.key} scope="col" rowSpan={rowSpan} aria-sort={ariaSort(column.key)} className={column.gap ? 'results-gap' : undefined}>
    <button type="button" className="results-sort" onClick={() => onSort(column.key)}>
      <span className="results-sort-label">{column.label}{column.label === t.p90 && <span className="sr-only">{t.within}</span>}</span>
      <span className="results-sort-mark" aria-hidden="true">{mark(column.key)}</span></button></th>;
  const who = (row: ReportRow) => ('agent' in row ? (row.agent ? `:agent:${row.agent.id}` : ':unassigned') : (row.tag ? `:tag:${row.tag.id}` : ':untagged'));
  return <div ref={strip} className="results-team-scroll" id={panelID('results-team', kind)} role="tabpanel" aria-labelledby={tabID('results-team', kind)}
    tabIndex={edges.over ? 0 : undefined} data-more-start={edges.start || undefined} data-more-end={edges.end || undefined} onScroll={measure}>
    <table className="results-agent-table results-team-table">
      <caption className="sr-only">{t.caption(kind, range)}</caption>
      <thead>
        <tr>
          <th scope="col" rowSpan={2} aria-sort={ariaSort('name')}><button type="button" className="results-sort" onClick={() => onSort('name')}>
            {kind === 'agent' ? t.agent : t.tag}<span className="results-sort-mark" aria-hidden="true">{mark('name')}</span></button></th>
          {head(columns[0], 2)}
          <th scope="colgroup" colSpan={3} className="results-gap"><span>{t.frt}</span></th>
          <th scope="colgroup" colSpan={3} className="results-gap"><span>{t.ttr}</span></th>
        </tr>
        <tr>{columns.slice(1).map((column) => head(column))}</tr>
      </thead>
      <tbody>{sortRows(rows, sort).map((row) => {
        const id = who(row);
        const rest = isRest(row);
        const name = 'agent' in row
          ? <>{row.agent ? row.agent.name : s.unassigned}{row.agent && !row.active && <> <span className="results-removed">{s.removed}</span></>}</>
          : row.tag ? <><span className="results-tag-hash" aria-hidden="true">#</span>{row.tag.name}</> : t.noTag;
        return <tr key={id} data-rest={rest || undefined}>
          <th scope="row">{name}</th>
          {columns.map((column) => {
            const label = <span className="results-narrow">{column.narrow}</span>;
            if (column.count) {
              const count = row[column.key as 'created' | 'waiting' | 'resolved'];
              return <td key={column.key} data-col={column.key} className={column.gap ? 'results-gap' : undefined}>
                {open(column.key, <>{label} <span className="results-count">{count}</span></>, 'results-sublink', id)}</td>;
            }
            const frt = column.key.startsWith('frt');
            return <td key={column.key} data-col={column.key} className={column.gap ? 'results-gap' : undefined}>{label}
              {timeCell(valueOf(row, column.key), frt ? row.answered : row.resolved, frt ? t.answeredWhat.full : t.resolvedWhat.full)}</td>;
          })}
        </tr>;
      })}</tbody>
    </table>
  </div>;
}
