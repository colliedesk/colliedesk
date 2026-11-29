import { useState } from 'react';
import type { ReactNode } from 'react';
import { backtestNeeds } from '../../api/backtests';
import type { Backtest, BacktestNeed, BacktestSortedFilter, BacktestSortedItem, BacktestSortedPage, BacktestSorting } from '../../api/backtests';
import { BookIcon, Icon, LockIcon, MailIcon, SearchIcon, SettingsIcon } from '../../ui/icons';
import { HelpTip } from '../../ui/help-tip';
import { SkeletonLine } from '../../ui/skeleton';
import { backtestMessages as m } from './backtest-messages';
import { percent, sharesOf } from './backtest-format';

// What came in: a run's sorting pass of the latest conversations (docs/user/ai-backtest.md "What came in").
// Presentational, like the report: the links a share, a need or a row opens come from the route.

export interface SortingLinks {
  sorted: (filter: BacktestSortedFilter, children: ReactNode, className?: string) => ReactNode;
  conversation: (conversationId: string, children: ReactNode, className?: string) => ReactNode;
}

// A wrench: a change to the product. Here, not in ui/icons.tsx, so it stays out of the first bundle.
const WrenchIcon = () => <Icon><path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z" /></Icon>;

const needIcon: Record<BacktestNeed, () => ReactNode> = { code_change: WrenchIcon, lookup: SearchIcon, knowledge: BookIcon, operation: SettingsIcon };

export function NeedMark({ need }: { need: BacktestNeed }) {
  const Mark = needIcon[need];
  return <><Mark />{m.need[need]}</>;
}

export const sortingLive = (s: BacktestSorting | null) => s !== null && (s.state === 'queued' || s.state === 'running');

// SortingProgress is the progress card while the run sorts, before any replay.
export function SortingProgress({ run }: { run: Backtest }) {
  const s = run.sorting;
  if (!s) return null;
  const done = s.sorted + s.failed;
  const spent = run.cost_micro_usd !== null ? m.usd(run.cost_micro_usd) : null;
  const estimate = run.estimate_micro_usd !== null ? m.usd(run.estimate_micro_usd) : null;
  return <section className="results-card bt-state" aria-labelledby="bt-progress">
    <div className="bt-state-top"><div role="status">
      <h2 id="bt-progress" tabIndex={-1}>{m.sortingTitle(done, s.sort_size)}</h2>
      <p>{run.counts.sampled === 0 ? m.sortingHelpSortOnly : m.sortingHelp}</p>
    </div></div>
    <div className="ai-bar" role="progressbar" aria-label={m.sortingProgress} aria-valuemin={0} aria-valuemax={s.sort_size} aria-valuenow={done}
      aria-valuetext={m.sortingProgressText(done, s.sort_size)}><i style={{ width: `${s.sort_size ? (done * 100) / s.sort_size : 0}%` }} /></div>
    <p className="results-muted">{m.sortingFoot(spent, estimate)}</p>
  </section>;
}

// fromDay: the day of the earlier run whose sorting this one shows (a comparison or a run again sorts once).
export function CameIn({ sorting: s, links, readsRows, fromDay }: { sorting: BacktestSorting; links: SortingLinks; readsRows: boolean; fromDay?: string }) {
  // The denominator is what was sorted, never what was to be.
  const automatedPct = percent(s.automated, s.sorted);
  const others = s.sorted - s.automated;
  const needs = backtestNeeds.filter((need) => s.needs[need] > 0).sort((a, b) => s.needs[b] - s.needs[a] || backtestNeeds.indexOf(a) - backtestNeeds.indexOf(b));
  const share = sharesOf(s.needs, backtestNeeds);
  return <section className="results-card bt-card" aria-labelledby="bt-came-in">
    <header><div className="heading-with-tip"><h2 id="bt-came-in">{m.cameIn}</h2><HelpTip label={m.cameIn} text={m.cameInTip} link={{ href: m.cameInDocs, label: m.learnMore }} /></div>
      {fromDay ? <span className="results-muted">{m.fromRun(fromDay)}</span>
        : sortingLive(s) ? <span className="bt-so-far">{m.sortedSoFar(s.sorted + s.failed, s.sort_size)}</span>
        : s.state === 'failed' ? <span className="bt-so-far">{m.sortedOf(s.sorted, s.sort_size)}</span>
          : <span className="results-muted">{m.sortedLatest(s.sorted)}</span>}
    </header>
    <div className="bt-auto">
      {/* Nothing sorted yet: no share to show. */}
      {s.sorted === 0 ? <p className="bt-big">—</p>
        : readsRows && s.automated > 0 ? links.sorted({ sorted: 'automated' }, `${automatedPct}%`, 'results-number') : <p className="bt-big">{automatedPct}%</p>}
      <p><strong>{s.sorted === 0 ? m.automatedNone : m.automatedLine(s.automated, s.sorted, automatedPct)}</strong>{s.sorted > 0 && m.automatedTail}</p>
    </div>
    {s.marked_spam > 0 && <p className="results-muted" data-quiet="state">{m.markedSpam(s.marked_spam)}</p>}
    {s.sorted > 0 && others === 0 ? <p className="results-muted">{m.allAutomated}</p> : needs.length > 0 && <div className="bt-sub">
      <div className="heading-with-tip"><h3>{m.otherNeeded(others)}</h3><HelpTip label={m.otherNeeded(others)} text={m.needsTip} /></div>
      <ul className="bt-causes bt-needs">{needs.map((need) => <li key={need}>
        <b>{s.needs[need]}</b>
        {readsRows ? links.sorted({ need }, <NeedMark need={need} />, 'bt-need') : <span className="bt-need"><NeedMark need={need} /></span>}
        <span className="bt-need-share">{share[need]}%<span className="bt-meter" aria-hidden="true"><i style={{ width: `${share[need]}%` }} /></span></span>
      </li>)}</ul>
    </div>}
    {s.failed > 0 && <p className="results-muted">{m.sortFailedCount(s.failed)}</p>}
    {s.removed > 0 && <p className="results-muted" data-quiet="state">{m.sortRemoved(s.removed)}</p>}
  </section>;
}

export function SortingTypes({ sorting: s, links, readsRows, featured }: { sorting: BacktestSorting; links: SortingLinks; readsRows: boolean; featured?: boolean }) {
  const [all, setAll] = useState(false);
  const types = s.types;
  const header = <div className="heading-with-tip"><h2 id="bt-types">{m.typesTitle}</h2><HelpTip label={m.typesTitle} text={m.typesTip} link={{ href: m.cameInDocs, label: m.learnMore }} /></div>;
  if (!types) {
    return <section className="results-card bt-card" aria-labelledby="bt-types" data-featured={featured || undefined}>
      <header>{header}</header>
      <div className="bt-empty"><p><strong>{m.noTypes}</strong></p><p className="results-muted">{m.noTypesHelp}</p></div>
    </section>;
  }
  const pct = percent(types.matched, types.labelled);
  const few = types.by_type.filter((type) => type.labelled < 5);
  const shown = all ? types.by_type : types.by_type.filter((type) => type.labelled >= 5);
  return <section className="results-card bt-card" aria-labelledby="bt-types" data-featured={featured || undefined}>
    <header>{header}<span className="results-muted">{m.withType(types.labelled)}</span></header>
    {types.labelled === 0 ? <p className="bt-headline">{m.noLabelled}</p> : <>
      <div className="bt-headline">{readsRows && types.matched > 0 ? links.sorted({ match: 'matched' }, `${pct}%`, 'results-number') : <p className="bt-big">{pct}%</p>}
        <p>{m.typesMatched(types.matched, types.labelled, pct)}</p></div>
      {shown.length > 0 && <table className="bt-table">
        <caption className="sr-only">{m.typesCaption}</caption>
        <thead><tr><th scope="col">{m.typesHead.type}</th><th scope="col" className="n hide-sm">{m.typesHead.labelled}</th>
          <th scope="col" className="n">{m.typesHead.matched}</th><th scope="col" className="n">{m.typesHead.share}</th></tr></thead>
        {/* Under 44 rem "With this type" goes: Matched keeps its denominator ("m of n"). */}
        <tbody>{shown.map((type) => <tr key={type.type}><th scope="row">{type.type}</th><td className="n hide-sm">{type.labelled}</td>
          <td className="n"><span className="hide-sm">{type.matched}</span><span className="bt-show-sm">{m.matchedOf(type.matched, type.labelled)}</span></td>
          <td className="n">{percent(type.matched, type.labelled)}%</td></tr>)}</tbody>
      </table>}
      {!all && few.length > 0 && <p className="results-muted"><button type="button" className="link-button" onClick={() => setAll(true)}>{m.fewTypes(few.length)}</button></p>}
      <p className="results-muted">{readsRows && types.labelled > types.matched ? links.sorted({ match: 'missed' }, m.typesMissed(types.labelled - types.matched)) : m.typesMissed(types.labelled - types.matched)}
        {m.typesLeftOut}</p>
    </>}
  </section>;
}

export interface SortedListProps {
  sorting: BacktestSorting;
  readsRows: boolean;
  filter: BacktestSortedFilter;
  onFilter: (filter: BacktestSortedFilter) => void;
  page?: BacktestSortedPage;
  loading: boolean;
  failed: boolean;
  onRetry: () => void;
  pageNumber: number;
  onPage: (page: number) => void;
  links: SortingLinks;
}

function SortedAs({ item, ended }: { item: BacktestSortedItem; ended: boolean }) {
  if (item.state === 'failed') return <span className="bt-sorted-kind">{m.notSorted(item.error_code ?? 'failed')}</span>;
  // A run that stopped will never sort what it had left.
  if (item.state === 'queued') return <span className="bt-sorted-kind">{ended ? m.notSortedStopped : m.notSortedYet}</span>;
  if (item.automated) return <span className="bt-sorted-kind"><MailIcon />{m.automated}</span>;
  return <span className="bt-sorted-kind">{item.need ? <NeedMark need={item.need} /> : ''}</span>;
}

function SortedType({ item }: { item: BacktestSortedItem }) {
  if (item.state === 'failed') return <span className="bt-sorted-type"><span>—</span></span>;
  if (item.state === 'queued') return <span className="bt-sorted-type" />;
  if (item.automated) return <span className="bt-sorted-type"><span>{m.notCounted}</span></span>;
  const matched = item.type_expected !== null && item.type_guess === item.type_expected;
  return <span className="bt-sorted-type">{item.type_expected ?? m.noType}
    {item.type_expected !== null && (matched || item.type_guess) && <span>{matched ? m.matchedWord : m.guessed(item.type_guess ?? '')}</span>}</span>;
}

export function SortedList(props: SortedListProps) {
  const { sorting: s, filter, onFilter, page, links } = props;
  const types = s.types;
  const others = s.sorted - s.automated;
  const needs = backtestNeeds.filter((need) => s.needs[need] > 0);
  const matchCounts = types ? { matched: types.matched, missed: types.labelled - types.matched, unlabelled: others - types.labelled } : undefined;
  const matchChoices = matchCounts ? (['matched', 'missed', 'unlabelled'] as const).filter((key) => matchCounts[key] > 0) : [];
  const chips: { key: keyof BacktestSortedFilter; field: string; value: string }[] = [];
  if (filter.sorted) chips.push({ key: 'sorted', field: m.sortedAs, value: filter.sorted === 'automated' ? m.automated : m.forAPerson });
  if (filter.need) chips.push({ key: 'need', field: m.needLabel, value: m.need[filter.need] });
  if (filter.match) chips.push({ key: 'match', field: m.typeLabel, value: m.match[filter.match] });
  const without = (key: keyof BacktestSortedFilter) => { const next = { ...filter }; delete next[key]; return next; };
  const from = page && page.items.length > 0 ? (props.pageNumber - 1) * 50 + 1 : 0;
  // Before the first conversation is sorted the counts are "—", not 0.
  const count = (n: number) => (s.sorted === 0 ? '—' : n);
  const ended = s.state === 'failed';
  return <section className="results-card bt-card" id="sorted" aria-labelledby="bt-sorted">
    <header><h2 id="bt-sorted">{m.sortedTitle}</h2></header>
    {!props.readsRows ? <p className="bt-empty bt-locked"><span><LockIcon /> {m.rowsLocked}</span></p> : <>
      <div className="bt-filters">
        <div className="results-windows" role="group" aria-label={m.sortedAs}>
          {/* All counts every conversation the list holds, those not sorted (failed, or left by a stop) too. */}
          <button type="button" aria-pressed={!filter.sorted} onClick={() => onFilter(without('sorted'))}>{m.sortedAll(count(s.sort_size - s.removed))}</button>
          <button type="button" aria-pressed={filter.sorted === 'automated'} onClick={() => onFilter({ ...filter, sorted: 'automated' })}>{m.sortedAutomated(count(s.automated))}</button>
          <button type="button" aria-pressed={filter.sorted === 'person'} onClick={() => onFilter({ ...filter, sorted: 'person' })}>{m.sortedPerson(count(others))}</button>
        </div>
        {needs.length >= 2 && <label>{m.needLabel} <select value={filter.need ?? ''} onChange={(event) => onFilter(event.target.value ? { ...filter, need: event.target.value as BacktestNeed } : without('need'))}>
          <option value="">{m.anyNeed}</option>{needs.map((need) => <option key={need} value={need}>{m.need[need]}</option>)}</select></label>}
        {matchChoices.length >= 2 && <label>{m.typeLabel} <select value={filter.match ?? ''}
          onChange={(event) => onFilter(event.target.value ? { ...filter, match: event.target.value as BacktestSortedFilter['match'] } : without('match'))}>
          <option value="">{m.anyMatch}</option>{matchChoices.map((key) => <option key={key} value={key}>{m.match[key]}</option>)}</select></label>}
      </div>
      {chips.length > 0 && <div className="filter-chips"><ul aria-label={m.activeFilters}>{chips.map((chip) => <li key={chip.key}>
        <span className="chip-field">{chip.field}</span> <span className="chip-value">{chip.value}</span>
        <button type="button" className="chip-remove" aria-label={m.remove(`${chip.field}: ${chip.value}`)} onClick={() => onFilter(without(chip.key))}>×</button></li>)}</ul>
        {/* Clears only the sorted conversations' own filters. */}
        <button type="button" className="link-button chips-clear" onClick={() => onFilter({})}>{m.clearFilters}</button></div>}
      {props.failed ? <div className="bt-empty" role="alert"><p className="error-copy">{m.sortedLoadFailed}</p><button type="button" onClick={props.onRetry}>{m.retry}</button></div>
        : props.loading && !page ? <div className="bt-skeleton"><p role="status" className="sr-only">{m.sortedLoading}</p><SkeletonLine width="70%" /><SkeletonLine width="55%" /><SkeletonLine width="62%" /></div>
          : page && page.items.length === 0 ? <div className="bt-empty"><p>{chips.length > 0 ? m.noMatch : m.noSorted}</p>
            {chips.length > 0 && <button type="button" onClick={() => onFilter({})}>{m.clearFilters}</button>}</div>
            : page && <>
              <div className="bt-rows-head bt-sorted-head" aria-hidden="true" data-types={types ? undefined : 'none'}>
                <span>{m.sortedHead.conversation}</span><span>{m.sortedHead.sortedAs}</span>{types && <span>{m.sortedHead.type}</span>}</div>
              <ul className="bt-rows bt-sorted" data-types={types ? undefined : 'none'}>{page.items.map((item) => {
                const number = item.number !== null ? `#${item.number}` : '';
                const line = [number, item.text_cleared ? m.reasonGone : item.reason ?? ''].filter(Boolean).join(' · ');
                return <li key={item.conversation_id}>{links.conversation(item.conversation_id, <>
                  <span className="bt-row-title"><strong>{item.subject}</strong><span>{line}</span></span>
                  <SortedAs item={item} ended={ended} />
                  {types && <SortedType item={item} />}
                </>)}</li>;
              })}</ul>
              {(props.pageNumber > 1 || page.next_before !== null) && <nav className="pagination" aria-label={m.sortedTitle}>
                <span>{m.pages(from, from + page.items.length - 1, page.total)}</span>
                <button type="button" className="icon-button" aria-label={m.previous} disabled={props.pageNumber <= 1} onClick={() => props.onPage(props.pageNumber - 1)}>‹</button>
                <button type="button" className="icon-button" aria-label={m.next} disabled={page.next_before === null} onClick={() => props.onPage(props.pageNumber + 1)}>›</button>
              </nav>}
            </>}
    </>}
  </section>;
}
