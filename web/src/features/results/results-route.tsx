import { useEffect, useState } from 'react';
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { api, InvalidRequestError } from '../../api/client';
import { resultsApi } from '../../api/results';
import type { WindowKey } from '../../api/results';
import { resultsMessages as m } from './results-messages';
import { ResultsAdmin } from './results-admin';
import { ResultsHelpCenterChoice } from './results-help-center-choice';
import type { HelpCenterLinks } from './results-help-center';
import { ResultsPage } from './results-page';
import type { NumberLink } from './results-page';
import { can } from '../../lib/can';
import { zonedDay } from '../../lib/zoned-day';
import { ResultsTeam } from './results-team';
import type { ReportLink } from './results-team';
import { daysOf, searchOf } from './results-team-period';
import type { TeamSearch } from './results-team-period';
import { BacktestResultsCard } from '../backtest/backtest-entry';
import './results.css';

// A number opens the inbox on the conversations it counts, in any status.
const numberLink: NumberLink = ({ result, className, children }) => <Link to="/" search={{ status: 'all', result }} className={className}>{children}</Link>;
const reportLink: ReportLink = ({ report, className, children }) => <Link to="/" search={{ status: 'all', report }} className={className}>{children}</Link>;
// Requests opened are the conversations customers started in the period; an article and a reply open themselves.
const helpLinks: HelpCenterLinks = {
  requests: (range, children, search) => <Link to="/" search={{ status: 'all', source: 'native', created_after: range.from, created_before: range.to, ...(search ? { search } : {}) }}>{children}</Link>,
  article: (articleId, children) => <Link to="/knowledge/articles/$articleId" params={{ articleId }}>{children}</Link>,
  conversation: (conversationId, children) => <Link to="/conversations/$conversationId" params={{ conversationId }}>{children}</Link>,
};

// The periods are in the address (?window=7d for the rolling cards, ?days= or ?from=&to= for the Team report), so a
// number opened from the page comes back to the same days.
export function ResultsRoute({ window = '30d', onWindow, team = {}, onTeam }: { window?: WindowKey; onWindow: (window: WindowKey) => void; team?: TeamSearch; onTeam: (team: TeamSearch) => void }) {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  // The numbers are computed in the background (the worker looks every 15 seconds); while the first ones
  // or the baseline are being worked out, the page asks again every 3 seconds so it updates by itself.
  // The read is one stored row (20 ms budget), so this costs nothing that matters.
  const results = useQuery({
    queryKey: ['results'], queryFn: () => resultsApi.get(), enabled: Boolean(me.data),
    refetchInterval: (query) => (query.state.data && (query.state.data.current === null || query.state.data.baseline_state === 'computing') ? 3_000 : false),
  });
  // "Updated 40 min ago" moves with the clock.
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const timer = setInterval(() => setNow(new Date()), 60_000);
    return () => clearInterval(timer);
  }, []);
  // The Team report's days are whole days in the workspace's timezone; it is its own query, so it shows while the
  // rolling numbers load, and it keeps the days shown while other days load. Counting the history the first time, it
  // asks again every 5 seconds. Each group is its own call (each stays within its budget): the tags load next to the
  // team members, so the By tag tab is ready when opened, and a slow or failed tags call leaves the rest as it is.
  const workspaceZone = me.data?.workspace.timezone ?? 'UTC';
  const today = zonedDay(now.toISOString(), workspaceZone);
  const days = daysOf(team, today);
  const report = useQuery({
    queryKey: ['results-report', days.from, days.to, 'agent'], queryFn: () => resultsApi.report(days.from, days.to, 'agent'), enabled: Boolean(me.data),
    placeholderData: keepPreviousData, refetchInterval: (query) => (query.state.data?.ready === false ? 5_000 : false),
  });
  const tags = useQuery({
    queryKey: ['results-report', days.from, days.to, 'tag'], queryFn: () => resultsApi.report(days.from, days.to, 'tag'), enabled: Boolean(me.data),
    placeholderData: keepPreviousData, refetchInterval: (query) => (query.state.data?.ready === false ? 5_000 : false),
  });
  const isAdmin = can(me.data, 'results:share');
  const client = useQueryClient();
  const shareLink = useQuery({ queryKey: ['results-share-link'], queryFn: resultsApi.shareLink, enabled: isAdmin });
  // The address of a link made now: it is shown once and never stored.
  const [created, setCreated] = useState<string>();
  const [replacedOld, setReplacedOld] = useState(false);
  const share = useMutation({
    mutationFn: async (action: 'create' | 'off') => {
      if (action === 'off') return { ...(await resultsApi.revokeShareLink()), url: undefined };
      return resultsApi.createShareLink();
    },
    onMutate: (action) => { setReplacedOld(action === 'create' && Boolean(shareLink.data?.link)); setCreated(undefined); },
    onSuccess: (answer) => { setCreated(answer.url); client.setQueryData(['results-share-link'], { link: answer.link }); },
  });
  const weekly = useMutation({
    mutationFn: resultsApi.setWeekly,
    onSuccess: () => client.invalidateQueries({ queryKey: ['results'] }),
  });
  const weeklyState = results.data?.weekly_email && weekly.isPending && weekly.variables !== undefined
    ? { ...results.data.weekly_email, subscribed: weekly.variables } : results.data?.weekly_email;
  const timezone = me.data?.timezone ?? 'UTC';
  const teamCard = <ResultsTeam report={report.data} busy={report.isPlaceholderData} failed={report.isError} onRetry={() => void report.refetch()}
    tags={tags.data} tagsBusy={tags.isPlaceholderData} tagsFailed={tags.isError} onRetryTags={() => void tags.refetch()}
    days={days} onDays={(next) => onTeam(searchOf(next, today))} today={today} workspaceTimezone={workspaceZone} viewerTimezone={timezone} link={reportLink}
    daysRefused={report.error instanceof InvalidRequestError ? report.error.message : undefined}
    connect={can(me.data, 'channels:update') ? <Link to="/settings/channels/$" params={{ _splat: '' }} className="button">{m.team.connect}</Link> : undefined} />;
  return <ResultsPage team={teamCard} results={results.data} loading={results.isPending || me.isPending} failed={results.isError || me.isError}
    onRetry={() => void results.refetch()} window={window} onWindow={onWindow}
    timezone={timezone} isAdmin={isAdmin} now={now} link={numberLink}
    backtest={<BacktestResultsCard isAdmin={can(me.data, 'ai_settings:update')} timezone={timezone} />}
    helpCenter={results.data && <ResultsHelpCenterChoice workspace={results.data.help_center} window={window} links={helpLinks}
      readsHelpCenters={can(me.data, 'help_center:read')} readsChannels={can(me.data, 'channels:read')} />}
    importLink={<Link to="/settings/data" className="button">{m.openImport}</Link>}
    ratings={me.data?.satisfaction} ratingsLink={can(me.data, 'workspace:update') ? (children) => <Link to="/settings/general" hash="satisfaction-heading">{children}</Link> : undefined}
    turnOnDrafts={<Link to="/settings/ai/$" params={{ _splat: '' }} className="results-sublink">{m.ai.shadow.turnOn}</Link>}
    admin={isAdmin ? <ResultsAdmin timezone={timezone} link={shareLink.data?.link} linkFailed={shareLink.isError} created={created} replacedOld={replacedOld}
      busy={share.isPending} shareFailed={share.isError} onCreate={() => share.mutate('create')} onTurnOff={() => share.mutate('off')}
      weekly={weeklyState} weeklyBusy={weekly.isPending} weeklyFailed={weekly.isError} onWeekly={(value) => weekly.mutate(value)} /> : undefined} />;
}
