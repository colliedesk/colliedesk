import { useEffect, useRef, useState } from 'react';
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { api, InvalidRequestError } from '../../api/client';
import { historyComputing, resultsHistoryApi } from '../../api/results-history';
import { resultsApi } from '../../api/results';
import type { WindowKey } from '../../api/results';
import { resultsMessages as m } from './results-messages';
import { historyPart } from './history/history-part';
import { asView, shownView } from './history/results-view';
import type { ResultsView } from './history/results-view';
import { useCheckoutReturn } from './history/use-checkout-return';
import { Part, PartUnavailable } from '../../ui/lazy-part';
import { panelID, tabID, Tabs } from '../../ui/tabs';
import { ResultsAdmin } from './results-admin';
import { ResultsHelpCenterChoice } from './results-help-center-choice';
import type { HelpCenterLinks } from './results-help-center';
import { ResultsPage } from './results-page';
import type { NumberLink } from './results-page';
import { can } from '../../lib/can';
import { zonedDay } from '../../lib/zoned-day';
import { ResultsTeam } from './results-team';
import { ResultsTime } from './results-time';
import { useTimeReport } from './use-time-report';
import type { ReportLink } from './results-team';
import { daysOf, searchOf } from './results-team-period';
import type { TeamSearch } from './results-team-period';
import { useNoBacktest } from '../backtest/backtest-data';
import { BacktestResultsCard } from '../backtest/backtest-entry';
import './results.css';
import { SandboxNote } from '../sandbox/sandbox';

// A number opens the inbox on the conversations it counts, in any status.
const numberLink: NumberLink = ({ result, className, children }) => <Link to="/" search={{ status: 'all', result }} className={className}>{children}</Link>;
const reportLink: ReportLink = ({ report, className, children }) => <Link to="/" search={{ status: 'all', report }} className={className}>{children}</Link>;
// Requests opened are the conversations customers started in the period; an article and a reply open themselves.
const helpLinks: HelpCenterLinks = {
  requests: (range, children, search) => <Link to="/" search={{ status: 'all', source: 'native', created_after: range.from, created_before: range.to, ...(search ? { search } : {}) }}>{children}</Link>,
  article: (articleId, children) => <Link to="/knowledge/articles/$articleId" params={{ articleId }}>{children}</Link>,
  conversation: (conversationId, children) => <Link to="/conversations/$conversationId" params={{ conversationId }}>{children}</Link>,
};

// The ids of the two views' tabs and panels.
const viewTabs = 'results-view';

// The periods are in the address (?window=7d for the rolling cards, ?days= or ?from=&to= for the Team report), so a
// number opened from the page comes back to the same days.
export function ResultsRoute({ window = '30d', onWindow, team = {}, onTeam, view: named, onView, checkoutReturned = false }: {
  window?: WindowKey; onWindow: (window: WindowKey) => void; team?: TeamSearch; onTeam: (team: TeamSearch) => void; view?: ResultsView; onView: (view: ResultsView) => void; checkoutReturned?: boolean;
}) {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  // "In your history" is the default for a trial with an imported history; ?view= wins. It is also read on the
  // numbers, to know whether there is a second view to offer.
  const trial = me.data ? me.data.plan?.plan === 'trial' : me.isError ? false : undefined;
  const view = asView(named);
  // The default is picked once per visit: changing a period on the numbers never moves to the other view.
  const [settled, setSettled] = useState<ResultsView>();
  const history = useQuery({
    queryKey: ['results-history'], queryFn: resultsHistoryApi.get, enabled: Boolean(me.data),
    refetchInterval: (query) => ((view ?? settled) !== 'numbers' && query.state.data && historyComputing(query.state.data) ? 3_000 : false),
  });
  // An address that names a period, or the weekly email, is about the numbers.
  const aimed = window === '7d' || team.days || team.from || team.to || location.hash === '#weekly-email' ? 'numbers' : undefined;
  const shown = view ?? settled ?? shownView(aimed, trial, history.data, history.isError);
  if (shown !== settled) setSettled(shown);
  // "Back to Reports" from the inbox returns to the view a number was opened on (inbox/filter-chips.tsx).
  useEffect(() => {
    if (shown) try { sessionStorage.setItem('colliedesk.results-view', shown); } catch { /* storage refused: the numbers */ }
  }, [shown]);
  const twoViews = view === 'history' || (history.data !== undefined && history.data.state !== 'none');
  const numbers = Boolean(me.data) && shown === 'numbers';
  useEffect(() => { if (twoViews || (view === undefined && trial)) historyPart.preload(); }, [twoViews, view, trial]);
  const checkout = useCheckoutReturn(checkoutReturned, can(me.data, 'billing:manage') ? me.data?.workspace.id : undefined);
  // The numbers are computed in the background (the worker looks every 15 seconds); while the first ones
  // or the baseline are being worked out, the page asks again every 3 seconds so it updates by itself.
  // The read is one stored row (20 ms budget), so this costs nothing that matters.
  const results = useQuery({
    queryKey: ['results'], queryFn: () => resultsApi.get(), enabled: numbers,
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
    queryKey: ['results-report', days.from, days.to, 'agent'], queryFn: () => resultsApi.report(days.from, days.to, 'agent'), enabled: numbers,
    placeholderData: keepPreviousData, refetchInterval: (query) => (query.state.data?.ready === false ? 5_000 : false),
  });
  const tags = useQuery({
    queryKey: ['results-report', days.from, days.to, 'tag'], queryFn: () => resultsApi.report(days.from, days.to, 'tag'), enabled: numbers,
    placeholderData: keepPreviousData, refetchInterval: (query) => (query.state.data?.ready === false ? 5_000 : false),
  });
  const readsTime = can(me.data, 'conversations:read');
  const noTime = useTimeReport(days, numbers && readsTime).data?.total.entries === 0;
  const noBacktest = useNoBacktest(numbers);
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
  const period = useRef<HTMLSelectElement>(null);
  // A sandbox shares no link, sends no weekly email and connects no channel.
  const sandbox = me.data?.workspace?.sandbox === true;
  const teamCard = <ResultsTeam periodRef={period} report={report.data} busy={report.isPlaceholderData} failed={report.isError} onRetry={() => void report.refetch()}
    tags={tags.data} tagsBusy={tags.isPlaceholderData} tagsFailed={tags.isError} onRetryTags={() => void tags.refetch()}
    days={days} onDays={(next) => onTeam(searchOf(next, today))} today={today} workspaceTimezone={workspaceZone} viewerTimezone={timezone} link={reportLink}
    daysRefused={report.error instanceof InvalidRequestError ? report.error.message : undefined}
    connect={!sandbox && can(me.data, 'channels:update') ? <Link to="/settings/channels/$" params={{ _splat: '' }} className="button">{m.team.connect}</Link> : undefined} />;
  // The two views are two pages, so choosing a tab draws the tab list anew: the focus goes back to that tab.
  const chosen = useRef<ResultsView>(undefined);
  useEffect(() => {
    if (!shown || chosen.current !== shown) return;
    chosen.current = undefined;
    document.getElementById(tabID(viewTabs, shown))?.focus();
  }, [shown]);
  const tabs = twoViews && shown ? <Tabs label={m.views.label} prefix={viewTabs} variant="underline" value={shown}
    onChange={(next) => {
      // Once confirmed and seen, the notice is done with.
      if (checkout.paid && shown === 'history') checkout.dismiss();
      chosen.current = next;
      onView(next);
    }}
    tabs={[{ id: 'history', label: m.views.history }, { id: 'numbers', label: m.views.numbers }]} /> : undefined;
  if (shown !== 'numbers') {
    return <main className="settings-page results-page" aria-busy={shown === undefined || undefined}>
      <header className="results-header"><div className="results-title"><h1>{m.heading}</h1><p>{m.descriptionAlone}</p></div></header>
      {tabs}
      {shown === undefined ? <p role="status" className="results-muted">{m.loading}</p>
        : <div className="history" role="tabpanel" id={panelID(viewTabs, shown)} aria-labelledby={tabID(viewTabs, shown)} tabIndex={-1}>
          <Part part={historyPart} failed={<PartUnavailable />} render={({ HistoryView }) => <HistoryView history={checkout.checking ? undefined : history.data} failed={history.isError}
            onRetry={() => void history.refetch()} confirming={checkout.confirming} paid={checkout.paid} onCheckAgain={checkout.checkAgain} />} />
        </div>}
    </main>;
  }
  const timeCard = readsTime ? <ResultsTime days={days} workspaceTimezone={workspaceZone} viewerTimezone={timezone} onChangeDays={() => period.current?.focus()} /> : undefined;
  return <ResultsPage tabs={tabs} team={<>{teamCard}{!noTime && timeCard}</>} timeEmpty={noTime ? timeCard : undefined} backtestEmpty={noBacktest} results={results.data} loading={results.isPending || me.isPending} failed={results.isError || me.isError}
    onRetry={() => void results.refetch()} window={window} onWindow={onWindow}
    timezone={timezone} isAdmin={isAdmin} now={now} link={numberLink}
    backtest={<BacktestResultsCard isAdmin={can(me.data, 'ai_settings:update')} timezone={timezone} />}
    helpCenter={results.data && <ResultsHelpCenterChoice workspace={results.data.help_center} window={window} links={helpLinks}
      readsHelpCenters={can(me.data, 'help_center:read')} readsChannels={can(me.data, 'channels:read')} />}
    importLink={<Link to="/settings/data" className="button">{m.openImport}</Link>}
    ratings={me.data?.satisfaction} ratingsLink={can(me.data, 'workspace:update') ? (children) => <Link to="/settings/general" hash="satisfaction-heading">{children}</Link> : undefined}
    turnOnDrafts={<Link to="/settings/ai/$" params={{ _splat: '' }} className="results-sublink">{m.ai.shadow.turnOn}</Link>}
    admin={!isAdmin ? undefined : sandbox ? <SandboxNote page="results" /> : <ResultsAdmin timezone={timezone} link={shareLink.data?.link} linkFailed={shareLink.isError} created={created} replacedOld={replacedOld}
      busy={share.isPending} shareFailed={share.isError} onCreate={() => share.mutate('create')} onTurnOff={() => share.mutate('off')}
      weekly={weeklyState} weeklyBusy={weekly.isPending} weeklyFailed={weekly.isError} onWeekly={(value) => weekly.mutate(value)} />} />;
}
