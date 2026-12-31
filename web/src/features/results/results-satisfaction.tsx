import type { ReactNode } from 'react';
import type { ResultsSatisfaction, ResultsSnapshot, WindowKey } from '../../api/results';
import type { Me } from '../../api/schemas';
import { HelpTip } from '../../ui/help-tip';
import { minSample } from './results-format';
import { range } from './results-dates';
import { resultsMessages } from './results-messages';
import type { NumberLink } from './results-rows';
import { percentDown } from './results-shadow';

const m = resultsMessages;
const s = resultsMessages.satisfaction;

export interface ResultsSatisfactionProps {
  snapshot?: ResultsSnapshot;
  window: WindowKey;
  timezone: string;
  link: NumberLink;
  // The workspace's rating settings (GET /auth/me); the share page has none and shows the totals only.
  settings?: Me['satisfaction'];
  // settingsLink opens Settings → General at the rating switch, for a person who may change it.
  settingsLink?: (children: string) => ReactNode;
  shared?: boolean;
}

// satisfactionEmpty says the card has no number: ratings are off, or none was asked for. A setting that blocks the
// requests is something to act on, so that card keeps its place.
export function satisfactionEmpty(snapshot: ResultsSnapshot | undefined, key: WindowKey, settings?: ResultsSatisfactionProps['settings']): boolean {
  if (!snapshot) return false;
  if (settings && !settings.enabled) return true;
  if (settings?.blocked_reason) return false;
  return !snapshot.windows[key].satisfaction?.asked;
}

const dash = <p className="results-value"><span aria-hidden="true">–</span><span className="sr-only">{m.noValue}</span></p>;

// ResultsSatisfaction is the Customer satisfaction card: the rating requests sent in the window and the customers' last
// answers to them, in total and per team member the conversation was assigned to when resolved. Every number opens its
// conversations. Every role reads it; a share link shows the totals only.
export function ResultsSatisfaction({ snapshot, window: key, timezone, link, settings, settingsLink, shared = false }: ResultsSatisfactionProps) {
  const span = snapshot?.windows[key].created;
  const rating = snapshot?.windows[key].satisfaction ?? undefined;
  if (shared && (!rating || rating.asked === 0)) return null;
  const header = <header><div className="heading-with-tip"><h2 id="results-satisfaction">{s.heading}</h2><HelpTip label={s.heading} text={shared ? s.howShared : s.how} /></div>
    {span && <p className="results-muted">{s.sent(range(span.from, span.to, timezone, true))}</p>}</header>;
  const card = (body: ReactNode) => <section className="results-card results-satisfaction" aria-labelledby="results-satisfaction">{header}{body}</section>;
  if (!snapshot) return card(<p className="results-muted">{m.calculating}</p>);
  if (!shared && settings && !settings.enabled) return card(<p className="results-muted">{s.off}{settingsLink && <> {settingsLink(s.turnOn)}</>}</p>);
  const blocked = !shared && settings?.enabled && settings.blocked_reason
    ? <div className="results-notice results-notice-warn"><p>{s.blocked[settings.blocked_reason]}</p>{settingsLink?.(s.fix)}</div> : null;
  if (!rating || rating.asked === 0) return card(<>{blocked}<p className="results-muted">{s.none(key)}</p></>);
  const open = (metric: string, text: string, className: string) => link({ result: `${snapshot.id}:${key}.${metric}`, className, children: text });
  const agents = rating.by_agent.filter((row) => row.rated > 0);
  return card(<>
    {blocked}
    <div className="results-ai-grid">
      <div><p className="results-cell-title">{s.ratedGood}</p>
        {rating.rate !== null ? <>{open('satisfaction_rated', percentDown(rating.rate), 'results-number')}
          <p className="results-muted">{open('satisfaction_good', s.good(rating.good), 'results-sublink')} · {open('satisfaction_bad', s.bad(rating.bad), 'results-sublink')}</p></>
          : <>{dash}<p className="results-muted">{m.needs(minSample, s.ratings)}{open('satisfaction_rated', m.soFar(rating.rated), 'results-sublink')}</p></>}</div>
      <div><p className="results-cell-title">{s.answered}</p>
        {rating.response_rate !== null ? open('satisfaction_rated', percentDown(rating.response_rate), 'results-number') : dash}
        <p className="results-muted">{open('satisfaction_asked', s.ofAsked(rating.rated, rating.asked), 'results-sublink')}</p></div>
      <div><p className="results-cell-title">{s.badRatings}</p>{open('satisfaction_bad', String(rating.bad), 'results-number')}
        <p className="results-muted">{s.followUp}</p></div>
    </div>
    {!shared && (agents.length === 0 ? <p className="results-muted">{s.noRatings}</p> : <AgentTable rows={agents} open={open} />)}
  </>);
}

function AgentTable({ rows, open }: { rows: ResultsSatisfaction['by_agent']; open: (metric: string, text: string, className: string) => ReactNode }) {
  return <table className="results-agent-table">
    <caption className="sr-only">{s.byAgent}</caption>
    <thead><tr><th scope="col">{s.agent}</th><th scope="col">{s.goodHead}</th><th scope="col">{s.badHead}</th><th scope="col">{s.ratedGood}</th></tr></thead>
    <tbody>{rows.map((row) => {
      const who = row.agent ? row.agent.id : 'unassigned';
      return <tr key={who}>
        <th scope="row" className={row.agent ? undefined : 'results-unassigned'}>{row.agent ? row.agent.name : s.unassigned}
          {row.agent && !row.active && <> <span className="results-removed">{s.removed}</span></>}</th>
        <td><span className="results-narrow">{s.goodHead} </span>{open(`satisfaction_good.${who}`, String(row.good), 'results-sublink')}</td>
        <td><span className="results-narrow">{s.badHead} </span>{open(`satisfaction_bad.${who}`, String(row.bad), 'results-sublink')}</td>
        <td><span className="results-narrow">{s.ratedGood} </span>{row.rate !== null ? percentDown(row.rate)
          : <><span className="results-needs" aria-hidden="true">{s.needsShort}</span><span className="sr-only">{s.needsLong(row.rated)}</span></>}</td>
      </tr>;
    })}</tbody>
  </table>;
}
