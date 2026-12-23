import { useId } from 'react';
import type { ReactNode } from 'react';
import type { Results } from '../../../api/results';
import type { ResultsHistory } from '../../../api/results-history';
import { formatDuration, perWeek } from '../results-format';
import type { HistoryAccess } from './history-conclusion';
import { CountLink, ProgressBar } from './history-links';
import { historyMessages as m, n } from './history-messages';

function Proof({ title, children }: { title: string; children: ReactNode }) {
  const id = useId();
  return <section aria-labelledby={id}><h3 id={id}>{title}</h3>{children}</section>;
}

const fact = (term: ReactNode, value: ReactNode) => <div><dt>{term}</dt><dd>{value}</dd></div>;

function Repeat({ history, access }: { history: ResultsHistory; access: HistoryAccess }) {
  const { articles, totals, window } = history;
  if (articles.state === 'computing') {
    const { progress } = articles;
    return progress ? <><p>{m.rows.readingAt(progress.done, progress.total)}</p><ProgressBar label={m.rows.reading} progress={progress} /></> : <p>{m.rows.reading}</p>;
  }
  if (articles.state === 'too_few') return <p>{m.proofs.tooFew}</p>;
  if (articles.state === 'import_again' || !totals.repeat_tickets || !totals.tickets || totals.questions === null) {
    return <><p>{m.proofs.importAgain}</p>{access.import && <p><a href="/settings/data" className="history-link">{m.openImport}</a></p>}</>;
  }
  if (totals.questions === 0) return <p>{m.questions.noneTwice(window?.days ?? 90)}</p>;
  const { repeat_tickets: repeat, tickets, drafts_ready: ready, articles_still_asked: stillAsked, still_asked_tickets: asking } = totals;
  return <>
    <CountLink result={repeat.result} className="results-number">{n(repeat.count)}</CountLink>
    <p>{m.proofs.askOne(totals.questions)}{m.proofs.ofTickets(tickets.count > 0 ? Math.round((repeat.count / tickets.count) * 100) : 0)}
      <CountLink result={tickets.result}>{n(tickets.count)}</CountLink></p>
    <dl className="history-facts">
      {ready !== null && fact(m.proofs.draftsReady, access.knowledge && ready > 0 ? <a href="/knowledge/gaps" className="history-link">{m.proofs.review(ready)}</a> : n(ready))}
      {stillAsked !== null && fact(m.proofs.stillAsked, n(stillAsked))}
      {asking && fact(m.proofs.askingThose, <CountLink result={asking.result}>{n(asking.count)}</CountLink>)}
    </dl>
  </>;
}

function Drafts({ history, access }: { history: ResultsHistory; access: HistoryAccess }) {
  const { state, progress, scored, close, partly, off, stopped, backtest_id: run } = history.drafts;
  const backtest = run && <a href={`/results/backtest/${run}`} className="history-link">{m.proofs.openBacktest}</a>;
  if (state === 'computing') return progress ? <><p>{m.proofs.scoringAt(progress.done, progress.total)}</p><ProgressBar label={m.rows.scoring} progress={progress} /></> : <p>{m.proofs.scoring}</p>;
  if (state === 'too_few') return <>{scored && <p><CountLink result={scored.result}>{n(scored.count)}</CountLink>{m.proofs.tooFewScored}</p>}<p>{backtest}</p></>;
  if (state === 'none' || !scored || !close) {
    return <><p>{m.proofs.noBacktest}</p><p>{access.backtest ? <a href="/results/backtest" className="history-link">{m.rows.runBacktest}</a> : m.rows.adminBacktest}</p></>;
  }
  return <>
    <CountLink result={close.result} className="results-number">{n(close.count)}</CountLink>
    <p>{m.proofs.of}<CountLink result={scored.result}>{n(scored.count)}</CountLink>{m.proofs.closeTo}</p>
    {stopped && <p>{m.proofs.stopped(scored.count)}</p>}
    <dl className="history-facts">
      {partly && fact(<span className="bt-score" data-score="partly">{m.proofs.partly}</span>, <CountLink result={partly.result}>{n(partly.count)}</CountLink>)}
      {off && fact(<span className="bt-score" data-score="off">{m.proofs.off}</span>, <CountLink result={off.result}>{n(off.count)}</CountLink>)}
      {backtest && fact(m.proofs.sideBySide, backtest)}
    </dl>
  </>;
}

// The team's own numbers in the old help desk: the 30-day baseline the page "Before and after" compares with.
function Team({ results, source, failed, onRetry }: { results?: Results; source: string; failed: boolean; onRetry: () => void }) {
  if (!results && failed) return <><p role="alert">{m.proofs.teamFailed(source)}</p><p><button type="button" onClick={onRetry}>{m.tryAgain}</button></p></>;
  if (!results || results.baseline_state === 'computing') return <p>{m.proofs.working(source)}</p>;
  const baseline = results.baseline;
  const window = baseline && baseline.import_status !== 'FAILED' ? baseline.windows['30d'] : undefined;
  const first = window?.first_response.median_seconds;
  const resolve = window?.resolution?.median_seconds;
  const weekly = window?.volume.per_week;
  if (!baseline || (first == null && resolve == null && weekly == null)) return <p>{m.proofs.noTimes}</p>;
  const counted = (metric: string, value: string, className?: string) => <CountLink result={`${baseline.id}:30d.${metric}`} className={className}>{value}</CountLink>;
  return <>
    {first != null && <>{counted('first_response', formatDuration(first), 'results-number')}<p>{m.proofs.firstResponse}</p></>}
    <dl className="history-facts">
      {resolve != null && fact(m.proofs.resolve, counted('resolution', formatDuration(resolve)))}
      {weekly != null && fact(m.proofs.perWeek, counted('volume', perWeek(weekly)))}
      {fact(m.proofs.compared, <a href="/results?view=numbers" className="history-link">{m.proofs.beforeAfter}</a>)}
    </dl>
  </>;
}

// HistoryProofs shows where the numbers come from: each count opens the tickets behind it.
export function HistoryProofs({ history, results, access, failed, onRetry }: {
  history: ResultsHistory; results?: Results; access: HistoryAccess; failed: boolean; onRetry: () => void;
}) {
  const source = history.source_name ?? 'Freshdesk';
  return <section className="results-card history-card" aria-labelledby="history-proofs">
    <header><h2 id="history-proofs">{m.proofs.heading}</h2><p className="results-muted">{m.proofs.hint}</p></header>
    <div className="history-proofs">
      <Proof title={m.proofs.repeat}><Repeat history={history} access={access} /></Proof>
      <Proof title={m.proofs.drafts}><Drafts history={history} access={access} /></Proof>
      <Proof title={m.proofs.team(source)}><Team results={results} source={source} failed={failed} onRetry={onRetry} /></Proof>
    </div>
  </section>;
}
