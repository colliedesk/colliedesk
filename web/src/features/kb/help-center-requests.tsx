import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { InvalidRequestError, request } from '../../api/client';
import type { Generated } from '../../api/schemas';
import { channelsApi } from '../../api/channels';
import { formatMonthDay } from '../../lib/format-date';
import { useHolds } from '../../lib/permissions-context';
import { useScrollToHashWhenReady } from '../../lib/scroll-to-hash';
import { messages } from '../../messages';
import { HelpTip } from '../../ui/help-tip';
import { helpCentersApi, helpCentersKey } from './help-centers-api';
import type { HelpCenterSummary } from './help-centers-api';
import { kbMessages } from './kb-messages';
import { teamLink, teamRel } from './team-link';
import './help-center-requests.css';

// HelpCenterRequests is a help center's Customer requests (#290): the switch of its Submit a request and My
// requests pages, which is its request channel being on (Settings → Channels shows the same state), and the
// requests waiting for the visitor to confirm their address, read-only. It saves on the click. The server asks for
// channels:update as well as help_center:update to change it, so a role without it reads the state instead; the
// waiting list needs contacts:read (the addresses are a contact's).

const text = {
  heading: 'Customer requests',
  label: 'Show Submit a request and My requests',
  help: 'Adds Submit a request and My requests to the help center. A request reaches the inbox once the customer confirms their email.',
  on: 'Customers can submit requests and see them in My requests.',
  off: 'Customers can’t submit requests on the help center.',
  form: 'Submit a request',
  requests: 'My requests',
  channel: 'Channel:',
  channelName: 'Help center requests',
  needsEmail: 'Customer requests need outgoing email, which this server cannot send yet.',
  learnMore: 'Learn more',
  waiting: 'Waiting for confirmation',
  waitingList: 'Requests waiting for confirmation',
  none: 'No request is waiting for its email to be confirmed.',
  expires: (day: string, files: number) => `Expires ${day}${files === 0 ? '' : files === 1 ? ' · 1 file' : ` · ${files} files`}`,
  more: (count: number) => `And ${count} more. Each one expires 7 days after it was sent.`,
  failed: 'The waiting requests could not be loaded.',
  suggest: 'Suggest articles before a request is sent',
  suggestHelp: 'When a customer writes a request, up to 3 articles that may answer it show before it is sent. Customers who say one answered them count as requests avoided in Results.',
};

// Read here only, so the first bundle (which carries help-centers-api) has none of it.
// The requests sent from a help center's Submit a request form that wait for the visitor to confirm them.
const pendingRequestsSchema = z.object({
  count: z.number().int(),
  requests: z.array(z.object({ id: z.string().uuid(), email: z.string(), subject: z.string(), created_at: z.string().datetime(), expires_at: z.string().datetime(), file_count: z.number().int() })),
}) satisfies z.ZodType<Generated<'HelpCenterPendingRequests'>>;

const pendingRequests = (id: string) => request(`/api/v1/help-centers/${id}/pending-requests`, pendingRequestsSchema);

const emailGuide = 'https://github.com/colliedesk/colliedesk/blob/main/docs/self-host/email.md';
const shown = 10;

export function HelpCenterRequests({ center, canManage, timezone }: { center: HelpCenterSummary; canManage: boolean; timezone: string }) {
  const client = useQueryClient();
  const holds = useHolds();
  const save = useMutation({
    mutationFn: (on: boolean) => helpCentersApi.update(center.id, { request_form: on }),
    // The primary's card reads GET /help-center, the channel pages the channels: all show the switch.
    onSuccess: () => Promise.all([['help-centers'], ['help-center'], ['channels'], ['help-center-pending', center.id]].map((queryKey) => client.invalidateQueries({ queryKey }))),
  });
  const on = save.isPending ? save.variables : center.request_form;
  const needsEmail = save.error instanceof InvalidRequestError && save.error.detail?.code === 'request_form_needs_email';
  const changes = canManage && holds('channels:update');
  // A channel's page links here (#help-center-requests-heading); the card is drawn after its data.
  useScrollToHashWhenReady(true, 'help-center-requests-heading');
  return <section className="hc-section" aria-labelledby="help-center-requests-heading">
    <h3 id="help-center-requests-heading">{text.heading}</h3>
    {changes
      ? <div className="field">
          <div className="heading-with-tip"><label className="field-inline"><input type="checkbox" checked={on} disabled={save.isPending} aria-describedby="help-center-requests-help"
            onChange={(event) => save.mutate(event.target.checked)} /><span>{text.label}</span></label>
            <HelpTip id="help-center-requests-help" label={text.heading} text={text.help} /></div>
          {center.request_form && !save.isPending && <Suggestions center={center} />}
          {center.request_form && !save.isPending && <Links center={center} />}
          {save.isError && <p role="alert" className="error-copy">{needsEmail
            ? <>{text.needsEmail} <a href={emailGuide} target="_blank" rel="noopener noreferrer">{text.learnMore}</a></>
            : save.error instanceof InvalidRequestError ? save.error.message : messages.settingsActionFailed}</p>}
        </div>
      : <><p className="muted-copy">{center.request_form ? text.on : text.off}</p>{canManage && center.request_form && <Suggestions center={center} />}</>}
    {holds('contacts:read') && <Waiting center={center} timezone={timezone} />}
  </section>;
}

// Suggestions is the switch of the articles shown before a request is sent ("Before you send"), under the requests
// switch while requests are on. It needs help_center:update only, so a role that cannot change channels still has it.
function Suggestions({ center }: { center: HelpCenterSummary }) {
  const client = useQueryClient();
  const save = useMutation({
    mutationFn: (on: boolean) => helpCentersApi.update(center.id, { request_suggestions: on }),
    onSuccess: () => Promise.all([['help-centers'], ['help-center']].map((queryKey) => client.invalidateQueries({ queryKey }))),
  });
  const on = save.isPending ? save.variables : center.request_suggestions;
  return <>
    <div className="heading-with-tip field-nested"><label className="field-inline"><input type="checkbox" checked={on} disabled={save.isPending}
      aria-describedby="help-center-suggestions-help" onChange={(event) => save.mutate(event.target.checked)} /><span>{text.suggest}</span></label>
      <HelpTip id="help-center-suggestions-help" label={text.suggest} text={text.suggestHelp} /></div>
    {save.isError && <p role="alert" className="error-copy field-nested">{save.error instanceof InvalidRequestError ? save.error.message : messages.settingsActionFailed}</p>}
  </>;
}

// Links opens the two pages on the help center while it is on (off, both answer 404), and the channel's page in Settings when the role reads channels.
function Links({ center }: { center: HelpCenterSummary }) {
  const holds = useHolds();
  const reads = holds('channels:read');
  const channels = useQuery({ queryKey: ['channels'], queryFn: channelsApi.list, enabled: reads });
  const channel = channels.data?.items.find((each) => each.type === 'help_center_request' && each.help_center_id === center.id);
  const base = center.url.replace(/\/+$/, '');
  return <p className="hc-requests-on">
    {center.enabled
      ? <><a href={teamLink(`${base}/requests/new`)} target="_blank" rel={teamRel}>{text.form}</a>
        <a href={teamLink(`${base}/requests`)} target="_blank" rel={teamRel}>{text.requests}</a></>
      : <span>{kbMessages.turnOnToOpen}.</span>}
    {channel && <span>{text.channel} <a href={`/settings/channels/${channel.id}`}>{text.channelName}</a></span>}
  </p>;
}

// Waiting is the newest requests nobody confirmed yet. Shown while the pages are on, and while some still wait
// after they were turned off (they expire as announced).
function Waiting({ center, timezone }: { center: HelpCenterSummary; timezone: string }) {
  const pending = useQuery({ queryKey: ['help-center-pending', center.id], queryFn: () => pendingRequests(center.id) });
  if (pending.isError) return center.request_form ? <p className="muted-copy">{text.failed}</p> : null;
  if (!pending.data || (!center.request_form && pending.data.count === 0)) return null;
  const { count, requests } = pending.data;
  return <div className="hc-pending">
    <h4>{text.waiting} <span className="hc-pending-count">{count}</span></h4>
    {count === 0 ? <p className="muted-copy">{text.none}</p>
      : <ul className="hc-pending-list" aria-label={text.waitingList}>
          {requests.slice(0, shown).map((request) => <li key={request.id}>
            <span className="hc-pending-email" title={request.email}>{request.email}</span>
            <span className="hc-pending-subject" title={request.subject}>{request.subject}</span>
            <span className="hc-pending-meta">{text.expires(formatMonthDay(request.expires_at, timezone), request.file_count)}</span>
          </li>)}
        </ul>}
    {count > shown && <p className="hc-pending-more">{text.more(count - shown)}</p>}
  </div>;
}
