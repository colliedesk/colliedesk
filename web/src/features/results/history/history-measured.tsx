import type { ResultsHistory } from '../../../api/results-history';
import { HelpTip } from '../../../ui/help-tip';
import { range } from '../results-dates';
import { CountLink } from './history-links';
import { historyMessages as m } from './history-messages';
import { HistoryMinutes } from './history-minutes';
import { HistorySum } from './history-sum';

// The server's range ends at the midnight after its last day.
const lastMoment = (end: string) => new Date(Date.parse(end) - 1).toISOString();

// hasMeasured is true once the last 30 days hold anything measured; until then the estimate stays.
export const hasMeasured = (measured: ResultsHistory['measured']) => measured !== null
  && measured.drafts_sent_unchanged.count + measured.auto_answered.count + measured.requests_avoided.count > 0;

// HistoryMeasured is what happened in Colliedesk in the last 30 days, added up as the estimate is.
export function HistoryMeasured({ history, measured, canShare, timezone }: {
  history: ResultsHistory; measured: NonNullable<ResultsHistory['measured']>; canShare: boolean; timezone: string;
}) {
  const { value } = history.minutes;
  const { drafts_sent_unchanged: sent, auto_answered: auto, requests_avoided: avoided, hours } = measured;
  const headline = value === null || hours === null ? (canShare ? m.headline.addMinutes : m.headline.needMinutes)
    : <><strong>{m.headline.hours(hours)}</strong> {m.headline.measured}</>;
  return <section className="results-card history-card" aria-labelledby="history-heading">
    <div className="history-head"><h2 id="history-heading" className="history-headline">{headline}</h2>
      <div className="heading-with-tip"><p className="history-about">{m.about.measured(range(avoided.from, lastMoment(avoided.to), timezone))}</p>
        <HelpTip label={m.about.measuredLabel} text={m.about.measuredText} /></div></div>
    <HistorySum measured total={hours} rows={[
      { name: m.rows.sent, detail: <>{m.rows.sentIn}<CountLink result={sent.result}>{m.rows.conversations(sent.count)}</CountLink></>, count: sent.count, minutes: value === null ? null : value / 2, hours: sent.hours },
      { name: m.rows.auto, detail: <><CountLink result={auto.result}>{m.rows.replies(auto.count)}</CountLink>{m.rows.sentByAI}</>, count: auto.count, minutes: value, hours: auto.hours },
      { name: m.rows.avoided, detail: m.rows.avoidedDetail, count: avoided.count, minutes: value, hours: avoided.hours },
    ]} />
    <div className="history-notes">
      <HistoryMinutes minutes={history.minutes} ask canEdit={canShare} />
      <p>{m.minutes.half}</p>
    </div>
  </section>;
}
