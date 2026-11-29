import type { ResultsSnapshot } from '../../api/results';
import { day } from './results-dates';
import { resultsMessages as m } from './results-messages';
import { percentDown } from './results-shadow';

type SinceStart = NonNullable<NonNullable<NonNullable<NonNullable<ResultsSnapshot['windows']['30d']['ai']>['auto_answer']>['since_start']>>;
type Row = SinceStart['days'][number];

// A calendar day of the workspace (YYYY-MM-DD) in full words, for a screen reader: "November 26".
const longDay = (date: string) => new Date(`${date}T00:00:00Z`).toLocaleDateString('en-US', { month: 'long', day: 'numeric', timeZone: 'UTC' });

// Bar is resolved, then awaiting, over the track of "needed a person", with the 80% target marked. Colour is never alone:
// the counts follow it on the next line.
function Bar({ row, target }: { row: Pick<Row, 'questions' | 'confirmed' | 'awaiting'>; target: number }) {
  const part = (n: number) => `${(n / row.questions) * 100}%`;
  return <span className="results-since-bar" aria-hidden="true">
    {row.confirmed > 0 && <span className="results-since-done" style={{ width: part(row.confirmed) }} />}
    {row.awaiting > 0 && <span className="results-since-waiting" style={{ width: part(row.awaiting) }} />}
    <span className="results-since-target" style={{ left: `${target * 100}%` }} />
  </span>;
}

// SinceStart is "Day N of 7" at the top of the live block: for each day since the workspace started (or its import
// finished), the share of that day's customer questions AI resolved, the ones still awaiting confirmation, and the ones
// that needed a person. A day's numbers are final 7 days after it. Hidden after day 30 (the server sends none).
export function SinceStart({ since }: { since: SinceStart }) {
  const s = m.ai.since;
  const over = since.day > since.of;
  const target = percentDown(since.target);
  const lead = over ? s.over(target) : s.lead(Math.max(1, since.day), since.of, since.from, target);
  const rows = since.days;
  const todayHasNone = rows.length <= 1 && rows.every((row) => row.questions === 0);
  const last = rows[rows.length - 1];
  return <div className="results-since">
    <p className="results-muted">{lead}</p>
    <p className="results-muted">{m.ai.shadow.zone(since.timezone)}</p>
    {todayHasNone && !over ? <p className="results-muted">{s.noEmailToday}</p> : <ol className="results-since-days">
      {rows.map((row) => {
        const today = row.day === since.day;
        if (row.questions === 0) {
          return <li key={row.date}><p className="results-since-head"><span><b data-today={today || undefined}>{s.day(row.day)}</b> · {day(row.date, 'UTC')} · {s.noEmail}</span></p></li>;
        }
        const share = row.coverage === null ? '–' : percentDown(row.coverage);
        return <li key={row.date}>
          <span className="sr-only">{s.read(row.day, longDay(row.date), share, row.confirmed, row.questions, row.awaiting, row.needed_person, row.final ? null : longDay(row.final_on))}</span>
          <p className="results-since-head" aria-hidden="true"><span><b data-today={today || undefined}>{s.day(row.day)}</b> · {day(row.date, 'UTC')}</span>
            <span className="results-since-share">{row.final ? share : s.soFar(share)}</span></p>
          <Bar row={row} target={since.target} />
          <p className="results-since-counts" aria-hidden="true">{s.counts(row.confirmed, row.awaiting, row.needed_person)}{row.final ? s.final : s.finalOn(day(row.final_on, 'UTC'))}</p>
        </li>;
      })}
      {over && since.questions > 0 && <li className="results-since-total">
        <p className="results-since-head"><span><b>{s.total(since.of)}</b></span><span className="results-since-share">{since.coverage === null ? '–' : percentDown(since.coverage)}</span></p>
        <Bar row={since} target={since.target} />
        <p className="results-since-counts">{s.counts(since.confirmed, since.awaiting, since.needed_person)}
          {rows.every((row) => row.final) || !last ? s.final : s.finalOn(day(last.final_on, 'UTC'))}</p>
      </li>}
    </ol>}
  </div>;
}
