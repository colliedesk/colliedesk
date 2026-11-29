import type { ReactNode } from 'react';
import type { ResultsSnapshot, WindowKey } from '../../api/results';
import { HelpTip } from '../../ui/help-tip';
import { day } from './results-dates';
import { minSample } from './results-format';
import { resultsMessages as m } from './results-messages';
import type { NumberLink } from './results-rows';

type Shadow = NonNullable<NonNullable<ResultsSnapshot['windows']['30d']['ai']>['shadow']>;

export interface ResultsShadowProps {
  snapshot?: ResultsSnapshot;
  window: WindowKey;
  link: NumberLink;
  isAdmin: boolean;
  // turnOn opens Settings → AI & agents (admins only).
  turnOn?: ReactNode;
  // live: drafts were at Auto in the window, so the line says what the shadow numbers are of.
  live?: boolean;
}

// Rounded down: 199 right of 200 is 99%, never 100% with a wrong one in it.
export const percentDown = (share: number) => `${Math.floor(share * 100 + 1e-9)}%`;

// A calendar day of the workspace (YYYY-MM-DD, midnight UTC once parsed) as the page writes days: "Nov 28".
const dayLabel = (date: string) => day(date, 'UTC');

// ByDay is the shadow numbers one day at a time, newest first, in the workspace's timezone (the days are cut there);
// days without an automatic draft are left out.
function ByDay({ shadow }: { shadow: Shadow }) {
  const s = m.ai.shadow;
  const days = shadow.days.filter((row) => row.eligible > 0).reverse();
  if (days.length === 0) return null;
  return <details className="results-days-detail">
    <summary>{s.byDay}</summary>
    <p className="results-muted">{s.zone(shadow.timezone)}</p>
    <table className="results-day-table">
      <thead><tr><th scope="col">{s.day}</th><th scope="col" className="n">{s.wouldSend}</th><th scope="col" className="n">{s.coverage}</th><th scope="col" className="n">{s.precision}</th></tr></thead>
      <tbody>{days.map((row) => {
        const labelled = row.right + row.wrong;
        return <tr key={row.date}><th scope="row">{dayLabel(row.date)}</th><td className="n">{s.dayOf(row.would_send, row.eligible)}</td>
          <td className="n">{percentDown(row.would_send / row.eligible)}</td>
          <td className="n">{labelled > 0 ? `${m.ai.upTo} ${percentDown(row.right / labelled)}` : '–'}</td></tr>;
      })}</tbody>
    </table>
  </details>;
}

// ResultsShadow is "Would have sent by itself", the last part of the AI drafts card: what AI would have sent on its
// own and how many of those a person sent unchanged. AI sends nothing; the line under the heading says so.
export function ResultsShadow({ snapshot, window: key, link, isAdmin, turnOn, live = false }: ResultsShadowProps) {
  const s = m.ai.shadow;
  const shadow = snapshot?.windows[key].ai?.shadow;
  const month = snapshot?.windows['30d'].ai?.shadow;
  const open = (metric: string, text: string, className: string) => snapshot
    ? link({ result: `${snapshot.id}:${key}.${metric}`, className, children: text }) : text;
  const noValue = <p className="results-value"><span aria-hidden="true">–</span><span className="sr-only">{m.noValue}</span></p>;
  const head = <div className="heading-with-tip"><h3 id="results-shadow">{s.heading}</h3><HelpTip label={s.heading} text={s.how} /></div>;

  let body: ReactNode;
  if (!snapshot) {
    body = <p className="results-muted">{m.calculating}</p>;
  } else if (!month || (month.eligible === 0 && !month.measuring)) {
    body = <p className="results-muted">{s.none} {isAdmin ? turnOn : s.agent}</p>;
  } else if (!shadow || shadow.eligible === 0) {
    body = <div className="results-ai-grid results-shadow-grid">
      <div><p className="results-cell-title">{s.precision}</p>{noValue}<p className="results-muted">{s.noDraft}</p></div>
      <div><p className="results-cell-title">{s.coverage}</p>{noValue}<p className="results-muted">{s.noDraft}</p></div>
    </div>;
  } else {
    const labelled = shadow.right + shadow.wrong;
    body = <><div className="results-ai-grid results-shadow-grid">
      <div><p className="results-cell-title">{s.precision}</p>
        {shadow.precision !== null && labelled >= minSample
          ? <><p className="results-value">{m.ai.upTo} {open('ai_shadow_precision', percentDown(shadow.precision), 'results-number')}</p>
            <p className="results-muted">{open('ai_shadow_right', s.right(shadow.right), 'results-sublink')} · {open('ai_shadow_wrong', s.wrong(shadow.wrong), 'results-sublink')}
              {' · '}{open('ai_shadow_unlabelled', s.unlabelled(shadow.unlabelled), 'results-sublink')}</p></>
          : <>{noValue}<p className="results-muted">{m.needs(minSample, s.labelled)}{open('ai_shadow_precision', m.soFar(labelled), 'results-sublink')}</p></>}</div>
      <div><p className="results-cell-title">{s.coverage}</p>
        {shadow.coverage !== null ? open('ai_shadow_would_send', percentDown(shadow.coverage), 'results-number') : noValue}
        <p className="results-muted">{open('ai_shadow_eligible', s.of(shadow.would_send, shadow.eligible), 'results-sublink')}</p></div>
    </div><ByDay shadow={shadow} /></>;
  }
  return <section className="results-shadow" aria-labelledby="results-shadow">{head}<p className="results-muted">{live ? s.lineLive : s.line}</p>{body}</section>;
}
