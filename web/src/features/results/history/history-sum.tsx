import type { ReactNode } from 'react';
import { historyMessages as m, n } from './history-messages';

export interface SumRow {
  name: string;
  // detail is the small line under the name: the tickets behind the count, the progress, or why there is none.
  detail?: ReactNode;
  // wait stands in for the numbers of a part that has none; otherwise count, with the minutes and hours when known.
  wait?: string;
  count?: number;
  minutes?: number | null;
  hours?: number | null;
}

// HistorySum is the sum written as on paper: one line a part, the hours under each other, then the total. The
// estimate, the measured month and the share page use the same table. A total shows only when the server gives one.
export function HistorySum({ rows, measured = false, total }: { rows: SumRow[]; measured?: boolean; total: number | null }) {
  const unit = measured ? m.sum.in30Days : m.sum.aMonth;
  return <table className="history-sum">
    <caption className="sr-only">{m.sum.caption}</caption>
    <thead><tr><th scope="col">{m.sum.part}</th><th scope="col">{measured ? m.sum.in30 : m.sum.ticketsMonth}</th><th scope="col">{m.sum.minutes}</th>
      <th scope="col">{measured ? m.sum.hours : m.sum.hoursMonth}</th></tr></thead>
    <tbody>{rows.map((row) => <tr key={row.name}>
      <th scope="row">{row.name}{row.detail && <span>{row.detail}</span>}</th>
      {row.wait !== undefined || row.count === undefined ? <td colSpan={3} className="history-wait">{row.wait ?? m.sum.notMeasured}</td> : <>
        <td>{n(row.count)}<span className="history-unit">{unit}</span></td>
        {row.minutes == null || row.hours == null ? <td colSpan={2}><span className="history-wait">{m.sum.noMinutes}</span></td>
          : <><td>{m.sum.times(row.minutes)}</td><td>{m.sum.h(row.hours)}</td></>}
      </>}
    </tr>)}</tbody>
    {total !== null && <tfoot><tr><th scope="row">{m.sum.total}</th><td /><td /><td>{m.sum.h(total)}</td></tr></tfoot>}
  </table>;
}
