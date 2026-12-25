import type { SharedResults } from '../../../api/results';
import { HelpTip } from '../../../ui/help-tip';
import { range } from '../results-dates';
import { historyMessages as m, n } from './history-messages';
import { HistorySum } from './history-sum';
import type { SumRow } from './history-sum';
import './history.css';

// HistoryShare is the share page's card: the totals of the team's history, with nothing to open.
export function HistoryShare({ history, timezone }: { history: NonNullable<SharedResults['history']>; timezone: string }) {
  const { window, source_name: source, articles, drafts, totals, hours_a_month: hours, minutes } = history;
  const total = hours !== null && hours > 0 ? hours : null;
  const days = range(window.from, window.to, timezone);
  const row = (name: string, part: { tickets_a_month: number | null; hours_a_month: number | null }, each: number | null, detail: string | null): SumRow =>
    part.tickets_a_month === null ? { name, wait: m.sum.notMeasured } : { name, detail, count: part.tickets_a_month, minutes: each, hours: part.hours_a_month };
  const facts = [
    [m.share.ticketsRead, totals.tickets === null ? null : n(totals.tickets)],
    [m.share.repeat, totals.questions === null || totals.repeat_tickets === null ? null : m.share.repeatValue(totals.questions, totals.repeat_tickets)],
    [m.proofs.draftsReady, totals.drafts_ready === null ? null : n(totals.drafts_ready)],
    [m.proofs.stillAsked, totals.articles_still_asked === null ? null : n(totals.articles_still_asked)],
  ].filter((entry): entry is [string, string] => entry[1] !== null);
  return <section className="results-card history-card" aria-labelledby="history-heading">
    <div className="history-head">
      <h2 id="history-heading" className="history-headline">{total === null ? m.share.other : <>{m.headline.about} <strong>{m.headline.hours(total)}</strong> {m.headline.offTheTeam}</>}</h2>
      {total === null ? <p className="history-about">{m.share.from(window.days, source, days)}</p>
        : <div className="heading-with-tip"><p className="history-about">{m.about.estimate(window.days, source, days)}</p><HelpTip label={m.about.estimateLabel} text={m.about.estimateShared} /></div>}
    </div>
    <HistorySum total={total} rows={[
      row(m.rows.articles, articles, minutes.value, m.rows.sharedArticles(window.days, source)),
      row(m.rows.drafts, drafts, minutes.value === null ? null : minutes.value / 2, drafts.close_percent === null ? null : m.rows.sharedDrafts(drafts.close_percent)),
    ]} />
    <dl className="history-facts history-facts-wide">{facts.map(([term, value]) => <div key={term}><dt>{term}</dt><dd>{value}</dd></div>)}</dl>
    {minutes.value !== null && total !== null && <div className="history-notes"><p><strong>{m.minutes.perReply(minutes.value)}</strong>. {m.minutes.half}</p></div>}
  </section>;
}
