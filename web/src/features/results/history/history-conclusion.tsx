import type { ReactNode } from 'react';
import { historyComputing } from '../../../api/results-history';
import type { ResultsHistory } from '../../../api/results-history';
import { HelpTip } from '../../../ui/help-tip';
import { range } from '../results-dates';
import { CountLink, ProgressBar } from './history-links';
import { historyMessages as m } from './history-messages';
import { HistoryMinutes } from './history-minutes';
import { HistorySum } from './history-sum';
import type { SumRow } from './history-sum';

// Fewer days than this make no monthly number.
const monthDays = 30;

export interface HistoryAccess { share: boolean; import: boolean; backtest: boolean; knowledge: boolean }

function headline(history: ResultsHistory, share: boolean): ReactNode {
  const { articles, drafts, hours_a_month: hours } = history;
  if (historyComputing(history)) return m.headline.computing;
  if (history.window && history.window.days < monthDays) return m.headline.short;
  if (articles.state !== 'ready' && drafts.state !== 'ready') return m.headline.notEnough;
  if (history.minutes.value === null) return share ? m.headline.addMinutes : m.headline.needMinutes;
  if (hours === null) return m.headline.notEnough;
  // Nothing adds up yet: never "About 0 hours".
  if (hours === 0) return m.headline.zero;
  return <>{m.headline.about} <strong>{m.headline.hours(hours)}</strong> {m.headline.offTeam}</>;
}

function articleRow(history: ResultsHistory, access: HistoryAccess, short: boolean): SumRow {
  const { articles, window, minutes } = history;
  const name = m.rows.articles;
  if (articles.state === 'computing') {
    const { progress } = articles;
    return { name, wait: m.sum.notReady, detail: progress ? <>{m.rows.readingAt(progress.done, progress.total)}<ProgressBar label={m.rows.reading} progress={progress} /></> : m.rows.reading };
  }
  if (articles.state === 'too_few') return { name, wait: m.sum.notMeasured, detail: m.rows.tooFewQuestions };
  if (articles.state === 'import_again') {
    return { name, wait: m.sum.notMeasured, detail: <>{m.rows.importAgain} {access.import && <a href="/settings/data" className="history-link">{m.openImport}</a>}</> };
  }
  const detail = articles.tickets && window && <><CountLink result={articles.tickets.result}>{m.rows.ticketCount(articles.tickets.count)}</CountLink>{m.rows.inDays(window.days)}</>;
  if (short) return { name, detail, wait: m.sum.noMonthly };
  if (articles.tickets_a_month === null) return { name, detail, wait: m.sum.notReady };
  return { name, detail, count: articles.tickets_a_month, minutes: minutes.value, hours: articles.hours_a_month };
}

function draftRow(history: ResultsHistory, access: HistoryAccess, short: boolean): SumRow {
  const { drafts, window, minutes } = history;
  const name = m.rows.drafts;
  if (drafts.state === 'computing') {
    const { progress } = drafts;
    return { name, wait: m.sum.notReady, detail: progress ? <>{m.rows.scoringAt(progress.done, progress.total)}<ProgressBar label={m.rows.scoring} progress={progress} /></> : m.rows.waitingToScore };
  }
  if (drafts.state === 'too_few') {
    return { name, wait: m.sum.notMeasured, detail: drafts.scored && <><CountLink result={drafts.scored.result}>{m.rows.draftCount(drafts.scored.count)}</CountLink>{m.rows.tooFewDrafts}</> };
  }
  if (drafts.state === 'none') {
    return { name, wait: m.sum.notMeasured, detail: <>{m.rows.noBacktest} {access.backtest ? <a href="/results/backtest" className="history-link">{m.rows.runBacktest}</a> : m.rows.adminBacktest}</> };
  }
  const detail = drafts.tickets && drafts.close_percent !== null && window && <>{m.rows.closeShare(drafts.close_percent)}
    <CountLink result={drafts.tickets.result}>{m.rows.ticketCount(drafts.tickets.count)}</CountLink>{drafts.stopped && drafts.scored ? m.rows.stopped(drafts.scored.count) : m.rows.inDays(window.days)}</>;
  if (short) return { name, detail, wait: m.sum.noMonthly };
  if (drafts.tickets_a_month === null) return { name, detail, wait: m.sum.notReady };
  // A person still reads and sends an AI draft: it saves half the minutes.
  return { name, detail, count: drafts.tickets_a_month, minutes: minutes.value === null ? null : minutes.value / 2, hours: drafts.hours_a_month };
}

// HistoryConclusion is the estimate: what the team's own history adds up to, and how.
export function HistoryConclusion({ history, access, emails, replaceNote, timezone }: {
  history: ResultsHistory; access: HistoryAccess;
  // emails: the server emails the reader when the numbers are ready.
  emails: boolean;
  // replaceNote says that measured numbers will take the estimate's place (after paying, before the first ones).
  replaceNote: boolean; timezone: string;
}) {
  const { window, articles, drafts, totals } = history;
  const computing = historyComputing(history);
  const short = window !== null && window.days < monthDays;
  const anyReady = articles.state === 'ready' || drafts.state === 'ready';
  const source = history.source_name ?? 'Freshdesk';
  const days = window && range(window.from, window.to, timezone);
  const askMinutes = history.snapshot_id !== null && !short && anyReady;
  const title = headline(history, access.share);
  const uncovered = articles.uncovered;
  const stillAsked = totals.still_asked_tickets;
  const gaps = access.knowledge && <a href="/knowledge/gaps" className="history-link">{m.openGaps}</a>;
  // With no hours to count and questions no article answers, the line under the title is the next step.
  const about = title === m.headline.zero && uncovered && uncovered.count > 0 ? <p className="history-about">{m.draftForHours}{gaps}</p>
    : computing ? <p className="history-about">{emails ? m.about.weEmail : m.about.updates}</p>
    : short ? <p className="history-about">{m.about.short(source, window.days, days!)}</p>
      : !anyReady ? totals.tickets && <p className="history-about">{m.about.held(source, totals.tickets.count)}</p>
        : window && <div className="heading-with-tip"><p className="history-about">{m.about.estimate(window.days, source, days!)}</p>
          <HelpTip label={m.about.estimateLabel} text={m.about.estimateText} /></div>;
  return <section className="results-card history-card" aria-labelledby="history-heading">
    <div className="history-head"><h2 id="history-heading" className="history-headline">{title}</h2>{about}</div>
    <HistorySum rows={[articleRow(history, access, short), draftRow(history, access, short)]} total={short ? null : history.hours_a_month} />
    <div className="history-notes">
      <HistoryMinutes minutes={history.minutes} ask={askMinutes} canEdit={access.share} />
      {drafts.state === 'ready' && !short && <p>{m.minutes.half}</p>}
      {uncovered && uncovered.count > 0 && <p><CountLink result={uncovered.result}>{m.rows.ticketCount(uncovered.count)}</CountLink>{m.uncovered(uncovered.count)}
        {gaps}</p>}
      {(totals.articles_still_asked ?? 0) > 0 && stillAsked && <p><CountLink result={stillAsked.result}>{m.rows.ticketCount(stillAsked.count)}</CountLink>{m.stillAsked(stillAsked.count)}</p>}
      {replaceNote && <p>{m.replaceEstimate}</p>}
    </div>
  </section>;
}
