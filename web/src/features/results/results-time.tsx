import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import type { ReactNode } from 'react';
import { timeCSV, timeReportApi } from '../../api/time-report';
import type { TimeCompany, TimeReport } from '../../api/time-report';
import { formatMinutes } from '../../lib/format-minutes';
import { HelpTip } from '../../ui/help-tip';
import { DownloadIcon } from '../../ui/icons';
import { SkeletonLine } from '../../ui/skeleton';
import { resultsMessages } from './results-messages';
import { teamRange } from './results-team-period';
import type { TeamDays } from './results-team-period';

const m = resultsMessages.time;
// What one CSV holds (the server refuses a larger one), and how many companies show before Show all.
const csvEntries = 50_000;
const shownAtOnce = 10;

const count = (value: number) => value.toLocaleString('en');

function Cell({ label, children }: { label: string; children: ReactNode }) {
  return <td><span className="results-narrow">{label}</span>{children}</td>;
}

function Numbers({ row }: { row: TimeReport['total'] }) {
  return <>
    <Cell label={m.time}>{formatMinutes(row.minutes)}</Cell>
    <Cell label={m.billable}>{formatMinutes(row.billable_minutes)}</Cell>
    <Cell label={m.conversations}>{count(row.conversations)}</Cell>
  </>;
}

function CompanyRow({ row, from, to }: { row: TimeCompany; from: string; to: string }) {
  const rest = row.company === null;
  return <tr data-rest={rest || undefined}>
    <th scope="row">{rest ? <span className="results-time-name">{m.noCompany}<HelpTip label={m.noCompany} text={m.noCompanyHow} /></span> : row.company}</th>
    <Numbers row={row} />
    <td>{row.entries <= csvEntries && <a className="button icon-button" href={timeCSV(from, to, row.company)} download data-tip={m.download}
      aria-label={rest ? m.downloadRest : m.downloadFor(row.company!)}><DownloadIcon /></a>}</td>
  </tr>;
}

interface ResultsTimeProps {
  days: TeamDays;
  workspaceTimezone: string;
  viewerTimezone: string;
  onChangeDays: () => void;
}

// ResultsTime is the time logged on the Team report's days, a row per company of the customers, each with its CSV.
export function ResultsTime({ days, workspaceTimezone, viewerTimezone, onChangeDays }: ResultsTimeProps) {
  const [all, setAll] = useState(false);
  // While other days load, the last ones stay (busy); their links and range are their own.
  const report = useQuery({ queryKey: ['time-report', days.from, days.to], queryFn: () => timeReportApi.get(days.from, days.to), placeholderData: keepPreviousData });
  const data = report.data;
  const from = data?.from ?? days.from;
  const to = data?.to ?? days.to;
  const range = teamRange(from, to);
  const empty = data !== undefined && data.total.entries === 0;
  const tooMany = data !== undefined && data.total.entries > csvEntries;
  const head = <header className="results-team-head">
    <div className="results-team-title">
      <div className="heading-with-tip"><h2 id="results-time">{m.heading}</h2><HelpTip label={m.heading} text={m.how} /></div>
      <p className="results-muted"><span>{range}</span>{workspaceTimezone !== viewerTimezone && <span>{resultsMessages.team.days(workspaceTimezone)}</span>}
        <button type="button" className="link-button" onClick={onChangeDays}>{m.changeDays}</button></p>
    </div>
    {data && !empty && !tooMany && <div className="results-team-actions"><a className="button" href={timeCSV(from, to)} download><DownloadIcon />{m.download}</a></div>}
  </header>;
  const card = (body: ReactNode) => <section className="results-card results-time" aria-labelledby="results-time" data-empty={empty || undefined}
    aria-busy={report.isPlaceholderData || undefined}>{head}{body}</section>;

  if (!data) {
    if (report.isError) {
      return card(<div className="results-team-state" role="alert"><h3>{m.failed}</h3><p>{m.failedBody}</p>
        <button type="button" onClick={() => void report.refetch()}>{resultsMessages.tryAgain}</button></div>);
    }
    return card(<>
      <div className="results-team-skeleton" aria-hidden="true">{[90, 76, 84].map((width) => <SkeletonLine key={width} width={`${width}%`} />)}</div>
      <p role="status" className="sr-only">{m.loading}</p>
    </>);
  }
  if (empty) return card(<p className="results-time-next">{m.nothing}</p>);
  const named = data.companies.filter((row) => row.company !== null);
  const rest = data.companies.find((row) => row.company === null);
  // The server's count includes the row without a company, which is always shown.
  const companies = data.companies_total - (rest ? 1 : 0);
  const shown = all ? named : named.slice(0, shownAtOnce);
  const capped = named.length < companies && (all || named.length <= shownAtOnce);
  return card(<>
    {tooMany && <p className="results-notice" data-quiet="state">{m.tooMany(count(data.total.entries), count(csvEntries))}</p>}
    <table className="results-agent-table results-time-table">
      <caption className="sr-only">{m.caption(range)}</caption>
      <thead><tr><th scope="col">{m.company}</th><th scope="col">{m.time}</th><th scope="col">{m.billable}</th><th scope="col">{m.conversations}</th>
        <th scope="col"><span className="sr-only">{m.csv}</span></th></tr></thead>
      <tbody>{[...shown, ...(rest ? [rest] : [])].map((row) => <CompanyRow key={row.company ?? ''} row={row} from={from} to={to} />)}</tbody>
      <tfoot><tr><th scope="row">{m.total}</th><Numbers row={data.total} /><td /></tr></tfoot>
    </table>
    {(named.length > shownAtOnce || capped) && <p className="results-team-foot results-muted">
      {named.length > shownAtOnce && <button type="button" className="link-button" onClick={() => setAll((now) => !now)}>{all ? m.showFewer : m.showAll(count(companies))}</button>}
      {capped && <span>{m.capped(count(named.length), count(companies))}</span>}
    </p>}
  </>);
}
