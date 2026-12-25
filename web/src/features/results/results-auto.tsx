import type { ResultsSnapshot, WindowKey } from '../../api/results';
import { HelpTip } from '../../ui/help-tip';
import { minSample } from './results-format';
import { resultsMessages as m } from './results-messages';
import type { NumberLink } from './results-rows';
import { percentDown } from './results-shadow';
import { SinceStart } from './results-since';

// autoAnswerOf is the window's live auto-answer block, when drafts were at Auto there or AI sent a reply in it.
export function autoAnswerOf(snapshot: ResultsSnapshot | undefined, key: WindowKey) {
  const auto = snapshot?.windows[key].ai?.auto_answer;
  return auto && (auto.on || auto.sent > 0) ? auto : undefined;
}

// ResultsAuto is "AI answers by itself", above the shadow block in the AI drafts card: replies AI sent on its own and the
// share a person checked right. Every number opens its conversations. Nothing when Auto was never on in the window.
export function ResultsAuto({ snapshot, window: key, link }: { snapshot?: ResultsSnapshot; window: WindowKey; link: NumberLink }) {
  const a = m.ai.auto;
  const auto = autoAnswerOf(snapshot, key);
  if (!snapshot || !auto) return null;
  const open = (metric: string, text: string, className: string) => link({ result: `${snapshot.id}:${key}.${metric}`, className, children: text });
  const noValue = <p className="results-value"><span aria-hidden="true">–</span><span className="sr-only">{m.noValue}</span></p>;
  const checked = auto.checked_right + auto.checked_wrong;
  return <section className="results-shadow results-auto" aria-labelledby="results-auto">
    <div className="heading-with-tip"><h3 id="results-auto">{a.heading}</h3><HelpTip label={a.heading} text={a.how} /></div>
    {auto.since_start && <SinceStart since={auto.since_start} />}
    <div className="results-ai-grid results-auto-grid">
      <div><p className="results-cell-title">{a.resolved}</p>
        {auto.coverage !== null ? open('ai_auto_confirmed', percentDown(auto.coverage), 'results-number') : noValue}
        {auto.questions > 0 && <p className="results-muted">{open('ai_auto_confirmed', a.ofQuestions(auto.confirmed, auto.questions), 'results-sublink')}
          {auto.didnt > 0 && <>{' · '}{open('ai_auto_didnt', a.didnt(auto.didnt), 'results-sublink')}</>}</p>}</div>
      <div><p className="results-cell-title">{a.sent}</p>
        {auto.sent > 0 ? <>{open('ai_auto_sent', String(auto.sent), 'results-number')}<p className="results-muted">{a.helpedQuiet(auto.helped, auto.silent)}</p></>
          : <>{noValue}<p className="results-muted">{a.nothing}</p></>}</div>
      <div><p className="results-cell-title">{a.checked}</p>
        {auto.precision !== null && checked >= minSample
          ? <>{open('ai_auto_checked_right', percentDown(auto.precision), 'results-number')}
            <p className="results-muted">{open('ai_auto_checked_right', a.right(auto.checked_right), 'results-sublink')} · {open('ai_auto_checked_wrong', a.wrong(auto.checked_wrong), 'results-sublink')}
              {auto.to_check > 0 && <>{' · '}{open('ai_auto_to_check', a.toCheck(auto.to_check), 'results-sublink')}</>}</p></>
          : <>{noValue}<p className="results-muted">{m.needs(minSample, a.checks)}{open('ai_auto_checked_right', m.soFar(checked), 'results-sublink')}
            {auto.to_check > 0 && <>{' · '}{open('ai_auto_to_check', a.toCheck(auto.to_check), 'results-sublink')}</>}</p></>}</div>
      <div><p className="results-cell-title">{a.cost}</p>
        {auto.confirmed > 0 && auto.cost_per_resolution_micro_usd !== null
          ? <p className="results-number results-number-plain">{a.dollars(auto.cost_per_resolution_micro_usd)}</p> : noValue}
        <p className="results-muted">{a.noCharge}</p></div>
    </div>
  </section>;
}
