import { useState } from 'react';
import type { ReactNode } from 'react';
import { backtestScores } from '../../api/backtests';
import type { Backtest, BacktestGroupEntry } from '../../api/backtests';
import { HelpTip } from '../../ui/help-tip';
import { formatDay } from '../../lib/format-date';
import { isLive } from './backtest-data';
import { backtestMessages as m } from './backtest-messages';
import { modelName, shares } from './backtest-format';
import type { Tally } from './backtest-format';

// A comparison's report (#99 comment 4): the model switch, the models side by side on one sample, the waiting card, and
// a run again against the run it replayed. Presentational, like the report.

export interface CompareLinks {
  run: (runId: string) => void;
  runLink: (runId: string, children: ReactNode) => ReactNode;
}

// closeShare is the close share as the totals card rounds it (largest remainder), so one run reads the same everywhere.
const closeShare = (tally: Tally) => shares(tally).close;
const neverStarted = (entry: BacktestGroupEntry) => entry.state === 'waiting' || (entry.state === 'cancelled' && entry.started_at === null);

export function ModelSwitch({ run, links }: { run: Backtest; links: CompareLinks }) {
  if (run.group.length < 2) return null;
  return <div className="bt-model-switch">
    <span id="bt-showing">{m.showing}</span>
    <div className="results-windows" role="group" aria-labelledby="bt-showing">
      {run.group.map((entry) => <button key={entry.run_id} type="button" aria-pressed={entry.run_id === run.id} onClick={() => links.run(entry.run_id)}>
        {modelName(entry.draft.model)}{entry.state !== 'finished' && <small>{entry.state === 'cancelled' && entry.started_at === null ? m.cancelledSmall : m.switchState[entry.state]}</small>}</button>)}
    </div>
  </div>;
}

// closeValue is a model's Close: its share and what it counts, "So far" while live, "—" with why before any score.
function closeValue(entry: BacktestGroupEntry): { value: string; small: string } {
  if (entry.state === 'waiting') return { value: '—', small: m.waitingWord };
  if (entry.state === 'cancelled' && entry.started_at === null) return { value: '—', small: m.cancelledWord };
  if (entry.scored === 0) return { value: '—', small: m.closeOf(0, entry.sample_size) };
  if (isLive(entry)) return { value: m.soFarPct(closeShare(entry.totals)), small: m.closeOf(entry.scored, entry.sample_size) };
  if (entry.state !== 'finished') return { value: `${closeShare(entry.totals)}%`, small: m.closeOf(entry.scored, entry.sample_size) };
  return { value: `${closeShare(entry.totals)}%`, small: m.closeOf(entry.totals.close, entry.scored) };
}

// costValue is a model's cost a draft: dollars, the provider's own unit, or why there is none.
function costValue(entry: BacktestGroupEntry): { value: string; small?: string } {
  if (entry.cost_per_draft_micro_usd !== null) return { value: m.usdFine(entry.cost_per_draft_micro_usd) };
  if (entry.provider_cost_per_draft !== null) return { value: m.providerCredits(entry.provider_cost_per_draft), small: m.providerCreditsUnit };
  if (neverStarted(entry) || entry.scored === 0) return { value: '—' };
  return { value: entry.draft.source !== 'server' ? m.billedByProvider : m.notPriced };
}

// marks says which models are the highest Close and the cheapest: only between finished runs, 2 or more of them, a tie
// marks each tied run, and cost compares only in one unit (dollars, or the credits of one provider).
function marks(group: BacktestGroupEntry[]) {
  const finished = group.filter((entry) => entry.state === 'finished' && entry.scored > 0);
  if (finished.length < 2) return { highest: new Set<string>(), cheapest: new Set<string>() };
  const top = Math.max(...finished.map((entry) => closeShare(entry.totals)));
  const highest = new Set(finished.filter((entry) => closeShare(entry.totals) === top).map((entry) => entry.run_id));
  const dollars = finished.filter((entry) => entry.cost_per_draft_micro_usd !== null);
  const credits = finished.filter((entry) => entry.cost_per_draft_micro_usd === null && entry.provider_cost_per_draft !== null);
  const oneProvider = new Set(credits.map((entry) => entry.draft.provider_label)).size === 1;
  const priced = dollars.length >= 2 ? dollars.map((entry) => ({ id: entry.run_id, cost: entry.cost_per_draft_micro_usd ?? 0 }))
    : credits.length >= 2 && oneProvider ? credits.map((entry) => ({ id: entry.run_id, cost: entry.provider_cost_per_draft ?? 0 })) : [];
  const low = priced.length >= 2 ? Math.min(...priced.map((item) => item.cost)) : -1;
  return { highest, cheapest: new Set(priced.filter((item) => item.cost === low).map((item) => item.id)) };
}

export function ModelsCompared({ run, readsRows, tagLink }: { run: Backtest; readsRows: boolean; tagLink: (tagId: string, children: ReactNode) => ReactNode }) {
  const [all, setAll] = useState(false);
  const group = run.group;
  if (group.length < 2) return null;
  const { highest, cheapest } = marks(group);
  const n = group[0].sample_size;
  const time = (entry: BacktestGroupEntry) => (entry.seconds_per_draft !== null ? m.seconds(entry.seconds_per_draft) : '—');
  // Tags of the shown run, the rule of By tag: those with 5 or more, then No tag.
  const tags = run.by_tag.filter((tag) => tag.tag_id !== null).sort((a, b) => b.replayed - a.replayed);
  const few = tags.filter((tag) => tag.replayed < 5);
  const none = run.by_tag.find((tag) => tag.tag_id === null);
  const shown = [...(all ? tags : tags.filter((tag) => tag.replayed >= 5)), ...(none ? [none] : [])];
  const tagClose = (entry: BacktestGroupEntry, tagId: string | null) => {
    const tag = entry.by_tag.find((item) => item.tag_id === tagId);
    return tag && tag.close + tag.partly + tag.off > 0 ? closeShare(tag) : null;
  };
  return <section className="results-card bt-card" aria-labelledby="bt-compare">
    <header><div className="heading-with-tip"><h2 id="bt-compare">{m.modelsCompared}</h2><HelpTip label={m.modelsCompared} text={m.modelsComparedTip} link={{ href: m.compareDocs, label: m.learnMore }} /></div>
      <span className="results-muted">{m.sameScoredBy(n, run.judge.model)}</span></header>
    {/* From 44 rem a table; below it one card per model with the same numbers (only one of the two is shown). */}
    <table className="bt-table bt-compare bt-compare-wide">
      <caption className="sr-only">{m.comparedCaption(n)}</caption>
      <colgroup><col className="lead" />{group.map((entry) => <col key={entry.run_id} />)}</colgroup>
      <thead><tr><td />{group.map((entry) => <th key={entry.run_id} scope="col" className="n">{modelName(entry.draft.model)}<small>{entry.draft.provider_label}</small></th>)}</tr></thead>
      <tbody>
        <tr><th scope="row">{m.score.close}</th>{group.map((entry) => {
          const value = closeValue(entry);
          const best = highest.has(entry.run_id);
          return <td key={entry.run_id} className={`n${best ? ' bt-best' : ''}`}>{value.value}<small>{value.small}</small>{best && <span className="bt-best-word">{m.highest}</span>}</td>;
        })}</tr>
        <tr><th scope="row">{m.costADraft}</th>{group.map((entry) => {
          const value = costValue(entry);
          const best = cheapest.has(entry.run_id);
          return <td key={entry.run_id} className={`n${best ? ' bt-best' : ''}`}>{value.value}{value.small && <small>{value.small}</small>}{best && <span className="bt-best-word">{m.cheapest}</span>}</td>;
        })}</tr>
        <tr><th scope="row">{m.timeADraft}</th>{group.map((entry) => <td key={entry.run_id} className="n">{time(entry)}</td>)}</tr>
      </tbody>
    </table>
    <ul className="bt-compare-cards" aria-label={m.comparedCaption(n)}>{group.map((entry) => {
      const close = closeValue(entry);
      const cost = costValue(entry);
      const state = entry.state !== 'finished' ? (entry.state === 'cancelled' && entry.started_at === null ? m.cancelledSmall : m.switchState[entry.state]) : '';
      return <li key={entry.run_id}><h3>{modelName(entry.draft.model)}<small>{entry.draft.provider_label}{state && ` · ${state}`}</small></h3><dl>
        <div><dt>{m.score.close}</dt><dd>{[close.value, close.small, highest.has(entry.run_id) ? m.highest : ''].filter(Boolean).join(' · ')}</dd></div>
        <div><dt>{m.costADraft}</dt><dd>{[cost.small ? `${cost.value} ${cost.small}` : cost.value, cheapest.has(entry.run_id) ? m.cheapest : ''].filter(Boolean).join(' · ')}</dd></div>
        <div><dt>{m.timeADraft}</dt><dd>{time(entry)}</dd></div>
      </dl></li>;
    })}</ul>
    {shown.length > 0 && <div className="bt-sub">
      <h3 id="bt-compare-tags">{m.closeByTag}</h3>
      <table className="bt-table bt-compare" aria-labelledby="bt-compare-tags">
        <colgroup><col className="lead" />{group.map((entry) => <col key={entry.run_id} />)}</colgroup>
        <thead><tr><th scope="col">{m.tag}</th>{group.map((entry) => <th key={entry.run_id} scope="col" className="n">{modelName(entry.draft.model)}</th>)}</tr></thead>
        <tbody>{shown.map((tag) => {
          const values = group.map((entry) => tagClose(entry, tag.tag_id));
          const known = values.filter((value): value is number => value !== null);
          const top = highest.size > 0 && new Set(known).size > 1 ? Math.max(...known) : -1;
          const name = tag.tag_id === null ? m.noTag : tag.name;
          return <tr key={tag.tag_id ?? 'none'}><th scope="row">{readsRows ? tagLink(tag.tag_id ?? 'none', name) : name}</th>
            {values.map((value, index) => <td key={group[index].run_id} className={`n${value === top ? ' bt-best' : ''}`}>
              {value === null ? '—' : `${value}%`}{value === top && <span className="sr-only">{m.highestSr}</span>}</td>)}</tr>;
        })}</tbody>
      </table>
      {!all && few.length > 0 && <p className="results-muted"><button type="button" className="link-button" onClick={() => setAll(true)}>{m.fewTags(few.length)}</button></p>}
    </div>}
    <p className="results-muted">{m.draftAloneFoot}</p>
  </section>;
}

function change(before: number, after: number) {
  const points = after - before;
  return points === 0 ? m.same : points > 0 ? m.up(points) : m.down(-points);
}

export function BeforeAndAfter({ run, timezone, links }: { run: Backtest; timezone: string; links: CompareLinks }) {
  const before = run.before;
  if (!before) return null;
  const day = formatDay(before.created_at, timezone);
  const afterDay = formatDay(run.created_at, timezone);
  // Both sides count the conversations scored in both runs (the API's compared): never a part of this run against the
  // earlier run's whole sample. Nothing compared yet is "—", not 0%.
  const compared = before.compared;
  const n = run.counts.sampled;
  const model = run.draft.model;
  const caption = compared === 0 ? m.nothingComparedYet(model) : isLive(run) ? m.comparedSoFar(compared, n, model)
    : run.state !== 'finished' && compared < n ? m.comparedPart(compared, n, model) : m.sameConversations(compared, model);
  const knowledge = (value: Backtest['knowledge']) => (value === 'as_of_reply' ? m.knowledgeThenShort : m.knowledgeNowShort);
  return <>
    {before.knowledge === 'as_of_reply' && run.knowledge === 'current' && before.kb_left_out > 0 && <div className="results-notice">
      <p data-quiet="state"><strong>{m.earlierLeftOut(before.kb_left_out)}</strong></p><HelpTip label={m.earlierLeftOut(before.kb_left_out)} text={m.earlierLeftOutTip} /></div>}
    <section className="results-card bt-card" aria-labelledby="bt-before">
      <header><div className="heading-with-tip"><h2 id="bt-before">{m.beforeAfter}</h2><HelpTip label={m.beforeAfter} text={m.beforeAfterTip(day)} link={{ href: m.rerunDocs, label: m.learnMore }} /></div>
        <span className="results-muted">{caption}</span></header>
      <table className="bt-table bt-compare">
        <caption className="sr-only">{m.beforeAfterCaption(day)}</caption>
        <colgroup><col className="lead" /><col /><col /><col /></colgroup>
        <thead><tr><td />
          <th scope="col" className="n">{links.runLink(before.run_id, m.beforeOn(day))}<small>{knowledge(before.knowledge)}</small></th>
          <th scope="col" className="n">{m.afterOn(afterDay)}<small>{knowledge(run.knowledge)}</small></th>
          <th scope="col" className="n">{m.changeHead}</th></tr></thead>
        <tbody>{backtestScores.map((score) => {
          if (compared === 0) return <tr key={score}><th scope="row">{m.score[score]}</th><td className="n">—</td><td className="n">—</td><td className="n bt-change">—</td></tr>;
          const a = shares(before.totals)[score];
          const b = shares(before.after_totals)[score];
          return <tr key={score}><th scope="row">{m.score[score]}</th><td className="n">{a}%</td><td className="n">{b}%</td><td className="n bt-change">{change(a, b)}</td></tr>;
        })}</tbody>
      </table>
      {run.counts.removed > 0 && <p className="results-muted">{m.removedFromBoth(run.counts.removed, day)}</p>}
    </section>
  </>;
}

// WaitingCard is a model of a comparison that runs after the one before it.
export function WaitingCard({ run }: { run: Backtest }) {
  const index = run.group.findIndex((entry) => entry.run_id === run.id);
  const previous = run.group.slice(0, Math.max(index, 0)).reverse().find((entry) => entry.state !== 'cancelled') ?? run.group[0];
  return <section className="results-card bt-state" aria-labelledby="bt-progress">
    <div className="bt-state-top"><div role="status">
      <h2 id="bt-progress" tabIndex={-1}>{m.waitingTitle}</h2>
      <p>{m.waitingStarts}{modelName(previous.draft.model)}{m.waitingLeave}</p>
      <p className="results-muted">{m.waitingFoot(index + 1, run.group.length, run.counts.sampled)}</p>
    </div></div>
  </section>;
}
