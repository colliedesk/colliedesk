import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { KeyboardEvent } from 'react';
import { articleRequestPart } from './article-request-part';
import { keepPreviousData, useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useParams, useSearch } from '@tanstack/react-router';
import { useCreateAction, useCreateMutation } from '../../api/use-create';
import { api, ReplyConflictError } from '../../api/client';
import { savedViewsApi } from '../../api/saved-views';
import type { BulkConversationChanges, UpdateConversationRequest } from '../../api/client';
import type { Conversation } from '../../api/schemas';
import { InboxPage } from './inbox-page';
import { leaveList, listIsBehind, passBehind, showList, showThread } from './list-return';
import { contactPart, ContactsPart } from '../contacts/contact-part';
import { lazyPart, PartUnavailable } from '../../ui/lazy-part';
import { apiQuery, defaultSort, inboxQueryFromSearch, isDefaultQuery } from '../../lib/inbox-query';
import type { InboxQuery, InboxQueryKey } from '../../lib/inbox-query';
import { scopedChannel } from '../../lib/inbox-scope';
import { track } from '../../lib/product-analytics';
import { agentSignatureName } from '../../lib/saved-reply-variables';
import { messages } from '../../messages';
import { BookmarkIcon } from '../../ui/icons';
import { useSettleTargets, useSLARefresh } from './sla-refresh';
import { markdownPart } from './markdown-body';
import { largeAttachmentWarning, outboundNotice } from './outbound-notice';
import { retryRefusalText } from './refusal-text';
import { aiDraftApi, decidedAutomatic, earlierWritten, waitingWritten } from './ai-draft-api';
import { can } from '../../lib/can';
import { highlightedStep, readSkipped } from '../onboarding/setup-steps';
import { useConversationPresence } from './use-conversation-presence';
import { useInboxViewing } from './use-inbox-activity';
import { autofixPreviewOn } from '../autofix/autofix-preview';
import { rememberRecent } from '../shell/recent-items';
import { mayTell, noticesOf } from './status-tell';
import { PermissionsContext } from '../../lib/permissions-context';
import { useInboxIntent } from '../shell/inbox-intents';
import type { TokenPermission } from '../../api/schemas';
import { MentionsPane, useMarkMentionsRead } from './mentions-pane';
import { mentionMessages } from './mention-messages';
import { useScrollToHashWhenReady } from '../../lib/scroll-to-hash';
import { helpCentersApi, helpCentersKey } from '../kb/help-centers-api';
import { usePhone } from '../../lib/use-phone';
import { restartQuery } from '../../lib/restart-query';

// errorMessage reads the message of an API error body, when the answer is one.
function errorMessage(result: unknown): string | undefined {
  if (typeof result !== 'object' || result === null || !('error' in result)) return undefined;
  const { error } = result as { error?: { message?: unknown } };
  return typeof error?.message === 'string' ? error.message : undefined;
}

function bulkActionOf(changes: BulkConversationChanges): 'status' | 'assign' | 'add_tag' | 'remove_tag' | undefined {
  if (changes.status) return 'status';
  if ('assignee_id' in changes) return 'assign';
  if (changes.add_tag_ids) return 'add_tag';
  if (changes.remove_tag_ids) return 'remove_tag';
  return undefined;
}


// StartUnavailable stands in for the window when its chunk cannot load: it takes the focus, and Escape or
// Close give it back to the New conversation button, so a broken network never strands the page.
function StartUnavailable({ onClose }: { onClose: () => void }) {
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => root.current?.focus(), []);
  const close = () => { onClose(); document.querySelector<HTMLElement>('[data-opens="new-conversation"]')?.focus(); };
  const keys = (event: KeyboardEvent) => {
    if (event.key === 'Escape') close();
    if (event.key !== 'Tab') return;
    // Two buttons only, so Tab and Shift+Tab both just swap between them (not the full dialogKeys trap).
    const buttons = root.current?.querySelectorAll('button') ?? [];
    event.preventDefault();
    (buttons[document.activeElement === buttons[0] ? 1 : 0] as HTMLElement | undefined)?.focus();
  };
  // Like the window it replaces, a click on the backdrop does not close it; it does not take the focus
  // either, so Escape still reaches this window.
  return <div className="dialog-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) event.preventDefault(); }}>
    <div className="dialog" role="alertdialog" aria-modal="true" aria-label={messages.newConversation} aria-describedby="start-unavailable" tabIndex={-1} ref={root}
      onKeyDown={keys}>
      <div id="start-unavailable"><PartUnavailable /></div>
      <div className="button-row"><button type="button" onClick={close}>{messages.reportClose}</button></div>
    </div>
  </div>;
}


// The views menu loads on its own chunk, so the first screen does not wait for it; until then its button
// shows, disabled. It asks for its data only when it opens.
const viewsPart = lazyPart(() => import('./saved-views-menu'));

function SavedViewsPart(props: { query: InboxQuery; timezone: string; onApply: (query: InboxQuery) => void }) {
  const part = viewsPart.use();
  if (part.status === 'ready') return <part.module.SavedViewsMenu {...props} />;
  return part.status === 'error' ? <PartUnavailable /> : <span className="filter-menu views-menu"><button type="button" className="icon-button" disabled><BookmarkIcon /><span className="sr-only">{messages.savedViewsTitle}</span></button></span>;
}

// How long a search term stays unchanged before it counts as a finished search, so typing "refund" is one search.
const searchSettleMs = 800;

// Typing changes these on every key, so they replace the address instead of adding to the history.
const typedKeys: InboxQueryKey[] = ['search', 'organization'];

// list 'mentions' puts the Mentions list in the list column (/mentions); the conversation opens beside it.
export function InboxRoute({ list }: { list?: 'mentions' } = {}) {
  const mentionsMode = list === 'mentions';
  const client = useQueryClient();
  const navigate = useNavigate();
  const params = useParams({ strict: false }) as { conversationId?: string };
  const search = useSearch({ strict: false });
  const filters = useMemo(() => inboxQueryFromSearch(search), [search]);
  const filterKey = apiQuery(filters, 1);
  // A page belongs to the filters it was turned for; new filters start on page 1.
  const [paging, setPaging] = useState({ key: filterKey, page: 1 });
  const page = paging.key === filterKey ? paging.page : 1;
  const setPage = (next: number) => setPaging({ key: filterKey, page: next });
  const [selectedId, setSelectedId] = useState<string>();
  // A row picked in the list shows at once, before the address follows. Once the address names another
  // conversation (the pick landed, a search palette row, the browser's Back or Forward), that one is on screen.
  const [address, setAddress] = useState(params.conversationId);
  if (address !== params.conversationId) {
    setAddress(params.conversationId);
    if (params.conversationId) setSelectedId(params.conversationId);
  }
  const query = useMemo(() => apiQuery(filters, page), [filters, page]);
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  // Opening a customer or a new conversation then waits for no download; a failure shows where it is used.
  // Once the inbox is idle, so opening a customer or a new conversation waits for no download.
  useEffect(() => { (window.requestIdleCallback ?? ((load: () => void) => setTimeout(load, 1000)))(contactPart.preload); }, []);
  // The header's Request article comes from its own chunk: asked for with the inbox, it is there when a conversation
  // opens, so the header's buttons do not move when it arrives.
  useEffect(() => articleRequestPart.preload(), []);
  // Always refetch when the inbox opens: mail may have arrived while the agent was in Settings.
  const conversations = useQuery({ queryKey: ['conversations', query], queryFn: ({ signal }) => api.conversations(filters.search ? query : `${query}&counts=true`, signal), refetchOnMount: 'always',
    // A new search or filter keeps the old rows on screen until its response arrives.
    placeholderData: keepPreviousData, enabled: !mentionsMode });
  // A search is reported once its term settled and its answer arrived: whether it found anything, never the term.
  const searchTerm = filters.search ?? '';
  const searchSettled = searchTerm !== '' && conversations.isSuccess && !conversations.isPlaceholderData;
  const hasResults = (conversations.data?.items.length ?? 0) > 0;
  // The order Due first gives this workspace's list, as the server last answered a request for it (waiting_longest
  // while reply targets are off). It is kept across filter changes, so the Sort menu does not flip while a page loads.
  const [dueSort, setDueSort] = useState<string>();
  const answeredSort = conversations.isPlaceholderData ? undefined : conversations.data?.sort;
  const askedSort = filters.sort ?? defaultSort;
  useEffect(() => { if (askedSort === 'due' && answeredSort) setDueSort(answeredSort); }, [askedSort, answeredSort]);
  // A cached answer counts at once, so the menu does not say Due first for a moment when the inbox opens again.
  const shownDueSort = askedSort === 'due' && answeredSort ? answeredSort : dueSort;
  const reportedSearch = useRef('');
  useEffect(() => {
    if (!searchSettled || reportedSearch.current === searchTerm) return;
    const timer = setTimeout(() => { reportedSearch.current = searchTerm; track('inbox_searched', { has_results: hasResults }); }, searchSettleMs);
    return () => clearTimeout(timer);
  }, [searchSettled, searchTerm, hasResults]);
  // A conversation reached by its address counts once; one picked from the list was counted when picked.
  const reportedOpen = useRef<string | undefined>(undefined);
  useEffect(() => {
    const id = params.conversationId;
    if (!id || reportedOpen.current === id) return;
    reportedOpen.current = id;
    track('conversation_opened', { source: 'link' });
  }, [params.conversationId]);
  const filtered = !isDefaultQuery(filters);
  // An empty Open view is either a new workspace or one that is caught up. The answer's status counts tell which; an
  // answer without them asks for one row of All.
  const emptyOpen = !filtered && page === 1 && conversations.data?.items.length === 0;
  const counts = conversations.isPlaceholderData ? undefined : conversations.data?.status_counts;
  const checkAny = emptyOpen && !counts;
  const anyConversation = useQuery({ queryKey: ['conversations', 'any'], queryFn: () => api.conversations('page=1&page_size=1'), enabled: checkAny });
  // A failed check is not proof of an empty workspace, so it never shows the new-workspace steps.
  const nothingOpen = emptyOpen && (counts ? counts.open + counts.pending + counts.resolved + counts.closed > 0
    : anyConversation.isError || (anyConversation.data?.items.length ?? 0) > 0);
  // On a phone the list and a conversation take turns on the screen (layout.css): only the one the address names is
  // in front of the person. Another is not open there: no presence, no mention marked read, no thread requests.
  const phone = usePhone();
  const activeID = phone ? params.conversationId : selectedId ?? params.conversationId;
  // With no conversation picked, the first row is the one on screen. It stays the one on screen for this list until
  // the person picks another, so a live refresh that puts a new row on top never swaps the thread and its reply box.
  const firstRow = mentionsMode || phone ? undefined : conversations.data?.items[0]?.id;
  const [pinned, setPinned] = useState<{ query: string; id: string }>();
  // A pin made on the wide layout ends when the screen narrows to the phone one (a phone turned upright).
  const pinnedID = !phone && !mentionsMode && pinned?.query === query ? pinned.id : undefined;
  // Rows kept from the previous filters are not this list's first row.
  const firstOfList = conversations.isPlaceholderData ? undefined : firstRow;
  useEffect(() => { if (!pinnedID && firstOfList) setPinned({ query, id: firstOfList }); }, [pinnedID, firstOfList, query]);
  const shownID = activeID ?? pinnedID ?? firstRow;
  const listed = conversations.data?.items.find((item) => item.id === shownID);
  // A conversation the agent opened stays on screen after it leaves the list, e.g. once resolved. It is
  // fetched alongside the list for a deep link, and seeded from every change so the panes never swap.
  // A chat conversation is read too when listed: only the conversation itself says which statuses would tell
  // its customer (status_notices), which the header and the details offer a quiet way for; so is an imported
  // one, whose detail says whether Freshdesk still answers it (synced_from). On the trial every one is, and again
  // with the activity poll's beat: only its detail says whether a reply could go (trial_reply_refusal), and that
  // ends with a domain verified elsewhere, a visitor who comes back or the hours of the daily limit.
  const onTrial = me.data?.plan?.plan === 'trial';
  const opened = useQuery({ queryKey: ['conversations', 'one', shownID], queryFn: () => api.conversation(shownID!),
    ...(onTrial && { staleTime: 0, refetchInterval: 20_000 }),
    enabled: Boolean(shownID && (!listed || onTrial || listed.channel === 'imported' || (mayTell(listed) && listed.status_notices === undefined))) });
  // Header, composer and timeline all belong to one ticket. With an address in the URL that is the ticket the
  // address names, once its row or its detail has loaded; until then nothing is shown for it, never the first
  // row of the list, whose composer would send a reply to the wrong customer.
  const detail = opened.data?.id === shownID ? opened.data : undefined;
  // The row is the newer while a change refetches the list; it borrows the detail's notices while their status agrees.
  // Only the detail has them (status_notices, and rating_on and chat_notices that say which are a rating's or the chat's).
  const withNotices = listed && detail?.status_notices && detail.status === listed.status ? { ...detail, ...listed } : listed;
  const fresh = withNotices ?? detail;
  // Whatever moves the conversation on screen out of the list (a reply puts it behind the waiting ones, off
  // the page; Resolve, an assignee or a tag takes it out of a filter; a teammate's change arrives), its row is
  // gone before its by-id read answers. Until then the panes keep the last of it shown, so the header, the
  // timeline and the reply box with its draft never leave the screen. A read that fails (deleted) lets it go,
  // and so does leaving it: a conversation opened again later never shows an earlier copy.
  const lastShown = useRef<Conversation>(undefined);
  if (fresh || lastShown.current?.id !== shownID) lastShown.current = fresh;
  const kept = !fresh && !opened.isError && lastShown.current?.id === shownID ? lastShown.current : undefined;
  const selected = fresh ?? kept;
  // A conversation the person opened (a row picked, or its address) heads Recent in the search palette.
  const workspaceId = me.data?.workspace?.id;
  const opening = activeID && selected?.id === activeID ? selected : undefined;
  useEffect(() => {
    if (workspaceId && opening) rememberRecent(workspaceId, { kind: 'conversation', id: opening.id, title: opening.subject, detail: opening.contact_name });
  }, [workspaceId, opening?.id, opening?.subject, opening?.contact_name]); // eslint-disable-line react-hooks/exhaustive-deps
  // An inbox left open reads the list (and the opened conversation) again when a target mark may change.
  // The Markdown of replies loads while the list does, before a conversation opens.
  useEffect(() => markdownPart.preload(), []);
  const refreshTargets = useCallback(() => void client.invalidateQueries({ queryKey: ['conversations'] }), [client]);
  useSLARefresh([...(conversations.data?.items ?? []), ...(opened.data ? [opened.data] : [])], refreshTargets);
  // A reply or a status change meets or stops a clock: the marks follow once the server has counted it.
  const settleTargets = useSettleTargets(refreshTargets);
  // The messages and time entries need only the id. A ticket opened by its address knows it from the URL, so
  // they go out together with the list and the detail instead of after one of them. Without an address the id
  // is the first row of the list, which is the one thing that has to be waited for.
  const openID = activeID ?? selected?.id;
  // What the session may read decides what the page asks for: a list it may not read is not asked for.
  const reads = (permission: TokenPermission) => can(me.data, permission);
  const timeline = useQuery({ queryKey: ['messages', openID], queryFn: () => api.messages(openID!), enabled: Boolean(openID) && reads('messages:read'),
    // Poll while a reply waits in the email outbox so its delivery status updates without a reload.
    refetchInterval: (query) => (query.state.data?.items.some((item) => item.delivery?.status === 'queued') ? 5000 : false) });
  // Opening a note that asked the person marks it read; a Mentions row or a mention email opens at the note.
  useMarkMentionsRead(openID, timeline.data?.items, me.data?.agent?.id);
  // Read on each render: opening a row changes the address, which renders the route again.
  const hash = window.location.hash.slice(1);
  useScrollToHashWhenReady(Boolean(timeline.data) && hash.startsWith('message-'), hash.startsWith('message-') ? hash : undefined);
  // Who else has which conversation open, from the activity poll the app already runs: no request of its own.
  const viewing = useInboxViewing();
  // Replies an AI agent left for a person to send (written drafts), shown above the composer of the open
  // conversation whether or not AI drafts are on. The inbox filter "has a draft waiting" finds the others.
  const drafts = useQuery({ queryKey: ['ai-drafts', openID], queryFn: () => aiDraftApi.list(openID!), enabled: Boolean(openID) && reads('ai_assist:read') });
  const selectedDrafts = waitingWritten(drafts.data?.items);
  const earlierDrafts = earlierWritten(drafts.data?.items);
  const shadowDrafts = useMemo(() => decidedAutomatic(drafts.data?.items), [drafts.data?.items]);
  // What happened to a draft sent from the card belongs to its conversation: opening another one hides it.
  const [draftNotice, setDraftNotice] = useState<{ conversationId: string; text: string }>();
  const afterDraft = (conversationId: string) => {
    void client.invalidateQueries({ queryKey: ['ai-drafts', conversationId] });
    void client.invalidateQueries({ queryKey: ['messages', conversationId] });
    return refresh();
  };
  // Asked for with the open ticket; the Time logged part of the details reads the answer.
  useQuery({ queryKey: ['time-entries', openID], queryFn: () => api.timeEntries(openID!), enabled: Boolean(openID) });
  // The side lists come after everything the open ticket needs: a browser allows six HTTP/1.1 connections per
  // host, and a request that waits for one is a request the person waits for.
  const agents = useQuery({ queryKey: ['agents'], queryFn: api.agents, enabled: reads('team:read') });
  const tags = useQuery({ queryKey: ['tags'], queryFn: api.tags, enabled: reads('tags:read') });
  // Fetched once and shared with Settings, so the picker opens from memory.
  const savedReplies = useQuery({ queryKey: ['saved-replies'], queryFn: api.savedReplies, enabled: reads('saved_replies:read') });
  // How replies leave is read for the mailbox the open conversation's replies leave from; the default
  // one for a conversation no channel carries yet. Replies that leave through another type (a chat
  // channel) have no mailbox to read.
  const repliesVia = selected?.channel_ref?.replies_via;
  const senderID = repliesVia?.id;
  const emailChannel = useQuery({ queryKey: senderID ? ['email-channel', senderID] : ['email-channel'],
    queryFn: () => (senderID ? api.emailChannelOf(senderID) : api.emailChannel()), enabled: reads('channels:read') && (!repliesVia || repliesVia.type === 'email') });
  // The default mailbox says whether customer mail arrives through it yet (the line under the title). With no
  // conversation open it is the query above; with one open it was read with the list, or goes out beside it.
  const defaultMailbox = useQuery({ queryKey: ['email-channel'], queryFn: api.emailChannel, enabled: reads('channels:read') }).data;
  const channelQuery = useQuery({ queryKey: ['channels', 'counts'], queryFn: api.channelCounts, enabled: reads('channels:read') });
  const channelList = channelQuery.data;
  const channelTypes = channelList?.types;
  // The list's title names a channel from this list, and a saved view from the sidebar's (read after the page's own
  // requests): the title asks for nothing of its own. A role that may not read channels, or a list that could not be
  // read, gets no names, so the title says "A channel" instead of staying blank.
  const channelNames = channelList?.items ?? ((me.data && !reads('channels:read')) || channelQuery.isError ? [] : undefined);
  const savedViews = useQuery({ queryKey: ['saved-views'], queryFn: savedViewsApi.list, enabled: false }).data?.items;
  // A group is a view of its own (#442), named from the list the sidebar read; asked for here, never.
  const groups = useQuery<{ items: Array<{ id: string; name: string }> }>({ queryKey: ['groups'], enabled: false }).data?.items;
  // An empty list is where the next setup step is offered; Quick start asks for the same steps, so this is one request.
  const listEmpty = conversations.data?.items.length === 0 && !filtered;
  // A sandbox has no setup and no mail to connect: its samples are the start, and its replies reach nobody (#116).
  const sandbox = me.data?.workspace?.sandbox;
  const setup = useQuery({ queryKey: ['setup'], queryFn: api.setupProgress, enabled: Boolean(listEmpty && me.data) && !sandbox });
  const emptyStep = highlightedStep(setup.data, me.data, me.data?.agent?.id ? readSkipped(me.data.agent.id) : false);
  const mailboxes = channelTypes?.find((info) => info.type === 'email')?.count ?? 0;
  // A type with two channels or more names the channel on each row and thread; with one, nothing changes.
  const several = new Set(channelTypes?.filter((info) => info.count > 1).map((info) => info.type));
  const channelLabel = (conversation: Conversation) => {
    const ref = conversation.channel_ref;
    return ref && several.has(ref.type) ? (ref.deleted ? messages.removedChannel(ref.name) : ref.name) : undefined;
  };
  // The help center the open conversation came through, once the workspace has two: one that is not the primary
  // says so by itself, so the list is read only for the primary.
  const cameThrough = selected?.help_center;
  const helpCenterCount = useQuery({ queryKey: helpCentersKey, queryFn: helpCentersApi.list,
    enabled: cameThrough?.primary === true && reads('help_center:read') }).data?.help_centers.length ?? 0;
  const helpCenterLabel = cameThrough && (!cameThrough.primary || helpCenterCount > 1) ? messages.cameThrough(cameThrough.name) : undefined;
  // Inside one channel the list's title already names it, so the rows leave it out; the open thread still says it.
  const rowChannelLabel = scopedChannel(filters) ? () => undefined : channelLabel;
  // Shared with the app shell, so the limits cost no extra request.
  const config = useQuery({ queryKey: ['public-config'], queryFn: api.config }).data;
  const limits = config?.limits;
  // The conversation's own channel comes first: off or removed, its replies wait whatever email can do.
  const via = selected?.channel_ref;
  // No channel carries the replies: its own was removed (they cannot be sent), or the one that would
  // carry them is not connected yet (they are saved, as they always were, and not sent).
  const removed = via?.deleted === true && via.replies_via === null;
  const channelNotice = via && (removed ? messages.channelRemoved(via.name) : via.replies_via === null ? messages.repliesNotConnected
    : via.replies_via.enabled ? undefined : messages.channelOff(via.replies_via.name));
  // While an import keeps it in sync with Freshdesk, replies are written there (#98); notes still go.
  const synced = detail?.synced_from === 'freshdesk';
  const refusal = onTrial ? detail?.trial_reply_refusal : undefined;
  // What a reply would meet after the refusal waits until the refusal is gone.
  const outbound = sandbox || refusal ? undefined : synced ? messages.syncedFromFreshdesk(selected?.origin?.external_id) : channelNotice ?? outboundNotice(emailChannel.data, can(me.data, 'channels:update'));
  // Which mailbox a reply leaves from, once there are two; and why, when the one it was pinned to is gone.
  const sender = via?.replies_via;
  const sendsFrom = !sender || outbound || refusal ? undefined : sender.instead_of ? messages.sendsInsteadOf(sender.instead_of.name, sender.name)
    : mailboxes > 1 ? messages.sendsFrom(sender.name) : undefined;
  // A reply that just failed may mean Gmail stopped sending; the channel is read again so the notice above
  // the composer follows without a reload.
  const failedDeliveries = timeline.data?.items.filter((item) => item.delivery?.status === 'failed').map((item) => item.id).join(',') ?? '';
  useEffect(() => {
    if (failedDeliveries) void client.invalidateQueries({ queryKey: ['email-channel'] });
  }, [client, failedDeliveries]);
  const [starting, setStarting] = useState(false);
  // Starting one picks a contact and the channel it leaves through, so it needs those reads as well. Until the
  // session answers it is allowed; the window itself waits for what it needs.
  const mayStart = !me.data || (['messages:send', 'channels:read', 'contacts:read'] as const).every(reads);
  // Search and New conversation are in the sidebar, on every page: what it asked for is done here.
  const [searchSignal, setSearchSignal] = useState(0);
  useInboxIntent((intent) => {
    if (intent === 'search') setSearchSignal((count) => count + 1);
    else if (mayStart) setStarting(true);
  });
  // An address that names a conversation is the thread view; on a phone it replaces the list (layout.css).
  const threadOpen = Boolean(params.conversationId);
  useLayoutEffect(() => (threadOpen ? showThread() : showList()), [threadOpen]);
  // Opening a conversation keeps the filters in the address, so Back returns to the same list.
  const openConversation = (id: string) => {
    reportedOpen.current = id;
    leaveList(id);
    setSelectedId(id);
    void navigate({ to: '/conversations/$conversationId', params: { conversationId: id }, search: filters });
  };
  // A resolve opens the next conversation in place of the one resolved (#269), and Undo opens that one again: the address
  // is replaced, not added to, so Back returns to the list (never to a resolved conversation) and the list stays behind.
  const advance = (from: string, to: string) => {
    passBehind(from, to);
    reportedOpen.current = to;
    setSelectedId(to);
    void navigate({ to: '/conversations/$conversationId', params: { conversationId: to }, search: filters, replace: true });
    showThread();
  };
  // The list as the cache holds it now: a resolve settles once the list was read again, before the page re-renders.
  const rowsNow = () => client.getQueryData<{ items: Conversation[] }>(['conversations', query])?.items.map((item) => item.id);
  // The next conversation's messages are asked for at the press, so it opens without waiting for them.
  const prefetch = (id: string) => {
    if (reads('messages:read')) void client.prefetchQuery({ queryKey: ['messages', id], queryFn: () => api.messages(id) });
    void client.prefetchQuery({ queryKey: ['time-entries', id], queryFn: () => api.timeEntries(id) });
  };
  // Back to the list the agent came from steps back in the history, so the browser's Back does not reopen the
  // conversation; a conversation reached by a link has no list behind it, so the list opens with its filters.
  const backToList = () => {
    if (params.conversationId && listIsBehind(params.conversationId)) window.history.back();
    else if (mentionsMode) void navigate({ to: '/mentions' });
    else void navigate({ to: '/', search: filters });
  };
  const refresh = () => client.invalidateQueries({ queryKey: ['conversations'] });
  // A change answers without status_notices (only GET has them): keep the ones known while the status is the
  // same; after a status change they wait for the refetch, since they depend on the status. Nor does it carry
  // trial_reply_refusal, which no change here lifts.
  const keepOpened = (changed: Conversation) => {
    client.setQueryData<Conversation>(['conversations', 'one', changed.id], (now) =>
      changed.status_notices === undefined && now?.status === changed.status && now.status_notices ? { ...now, ...changed } : { ...changed, trial_reply_refusal: now?.trial_reply_refusal });
    return refresh();
  };
  const agentId = me.data?.agent?.id;
  const update = useMutation({ mutationFn: ({ conversationId, changes }: { conversationId: string; changes: UpdateConversationRequest }) => api.updateConversation(conversationId, changes),
    onSuccess: (changed, { conversationId, changes }) => {
      // Resolving or closing discards the drafts that wait (a trigger on the server): read them again.
      if (changes.status) { track('conversation_status_changed', { to: changes.status }); settleTargets(); void client.invalidateQueries({ queryKey: ['ai-drafts', conversationId] }); }
      if (changes.assignee_id) track('conversation_assigned', { to_self: changes.assignee_id === agentId });
      return keepOpened(changed);
    } });
  const bulkUpdate = useMutation({ mutationFn: ({ ids, changes }: { ids: string[]; changes: BulkConversationChanges }) => api.bulkUpdateConversations(ids, changes),
    onSuccess: (_result, { ids, changes }) => {
      const action = bulkActionOf(changes);
      if (action) track('bulk_action_applied', { action, count: ids.length });
      if (changes.status) for (const id of ids) void client.invalidateQueries({ queryKey: ['ai-drafts', id] });
    },
    // A refusal usually means a row is gone or changed under the agent; reload so the list shows it.
    onSettled: refresh });
  // Spam moves conversations out of every list but Spam (or back) and stops (or restarts) their clocks.
  const spam = useMutation({ mutationFn: ({ ids, spam }: { ids: string[]; spam: boolean }) => api.markSpam(ids, spam),
    onSuccess: () => settleTargets(), onSettled: refresh });
  const addTag = useMutation({ mutationFn: ({ conversationId, tagId }: { conversationId: string; tagId: string }) => api.addConversationTag(conversationId, tagId), onSuccess: keepOpened });
  const removeTag = useMutation({ mutationFn: ({ conversationId, tagId }: { conversationId: string; tagId: string }) => api.removeConversationTag(conversationId, tagId), onSuccess: keepOpened });
  const createTag = useCreateMutation({ create: ({ name }: { conversationId: string; name: string }, key: string) => api.createTag(name, key), onSuccess: (tag, variables) => {
    void client.invalidateQueries({ queryKey: ['tags'] });
    addTag.mutate({ conversationId: variables.conversationId, tagId: tag.id });
  } });
  // A message carries the key of its send: the reply box's own (kept with its draft, so a reload can ask
  // whether it arrived), or one per conversation and text; a retry of the same text reuses it, so the server
  // stores the message once however many times it is asked.
  type Send = { conversationId: string; kind: 'outgoing' | 'note'; body: string; files?: File[]; cc?: string[]; seen?: number; aiDraft?: string; key?: string; mentions?: string[] };
  const message = useCreateAction(({ conversationId, kind, body, files, cc, seen, aiDraft, key, mentions }: Send, pressKey: string) =>
    (mentions?.length ? api.createMessage(conversationId, kind, body, files, cc, seen, aiDraft, key ?? pressKey, undefined, mentions)
      : api.createMessage(conversationId, kind, body, files, cc, seen, aiDraft, key ?? pressKey)));
  const testMessage = useCreateAction((_nothing: void, key: string) => api.sendTestMessage(undefined, key));
  const sent = useMutation({ mutationFn: message.run,
    // The conversation the message went to, which the person may have left while it was sending.
    onSuccess: (_sent, { conversationId, aiDraft, kind }) => {
      if (aiDraft) void client.invalidateQueries({ queryKey: ['ai-drafts', conversationId] });
      if (kind === 'outgoing') settleTargets();
      return client.invalidateQueries({ queryKey: ['messages', conversationId] });
    },
    // A reply refused for a newer one: the timeline shows it at once. Any other refusal reads the conversation
    // again: a sync with Freshdesk started meanwhile, or the trial now refuses, and its notice and the held reply show.
    onError: (error, { conversationId }) => {
      if (error instanceof ReplyConflictError) void client.invalidateQueries({ queryKey: ['messages', conversationId] });
      else void client.invalidateQueries({ queryKey: ['conversations', 'one', conversationId] });
    } });
  const retryDelivery = useMutation({ mutationFn: ({ conversationId, messageId }: { conversationId: string; messageId: string }) => api.retryDelivery(conversationId, messageId),
    onSuccess: (retried) => client.invalidateQueries({ queryKey: ['messages', retried.conversation_id] }) });
  // The others see that this tab has the conversation open and whether a reply is being written; the first
  // announce waits for the requests above, so it never delays opening the ticket.
  const [writingReply, setWritingReply] = useState(false);
  const presence = useConversationPresence(selected?.id, writingReply);
  // A refusal belongs to the conversation it happened in; opening another one hides it.
  const retryError = retryDelivery.isError && retryDelivery.variables?.conversationId === selected?.id ? retryDelivery.error : undefined;
  const applyQuery = (next: InboxQuery) => {
    // Typing a search widens the status to All by itself; that is not a choice of the person.
    const typing = (next.search ?? '') !== (filters.search ?? '');
    // The menus that change the other filters report them (filter-analytics.ts).
    if (!typing && (next.status ?? '') !== (filters.status ?? '')) track('inbox_filtered', { filter: 'status' });
    const replace = typedKeys.some((key) => (next[key] ?? '') !== (filters[key] ?? ''));
    void navigate({ to: params.conversationId ? '/conversations/$conversationId' : '/', params: params.conversationId ? { conversationId: params.conversationId } : {}, search: next, replace });
  };
  return <PermissionsContext.Provider value={me.data?.permissions}><InboxPage hosted={config?.billing.enabled ?? false} workspaceId={me.data?.workspace?.id} conversations={conversations.data?.items} selected={selected} timeline={selected ? timeline.data?.items : undefined} timelineRules={selected ? timeline.data : undefined}
    agents={agents.data?.items} tags={tags.data?.items} timezone={me.data?.timezone}
    start={{ setup: sandbox ? undefined : setup.data, me: me.data, step: emptyStep, admins: me.data?.plan?.admins }}
    onTestMessage={mailboxes > 0 ? () => testMessage.run().then((test) => {
      void client.invalidateQueries({ queryKey: ['conversations'] });
      openConversation(test.conversation_id);
    }) : undefined}
    statusCounts={conversations.data?.status_counts} dueSort={shownDueSort} page={page} hasNextPage={(conversations.data?.items.length ?? 0) === (conversations.data?.page_size ?? 50)} pageSize={conversations.data?.page_size ?? 50} onPage={setPage}
    onSelect={(id) => { track('conversation_opened', { source: 'list' }); openConversation(id); }}
    threadOpen={threadOpen} onBack={backToList}
    onAdvance={mentionsMode ? undefined : advance} rowsNow={rowsNow} onPrefetch={prefetch}
    query={filters}
    channels={channelNames} savedViews={groups ? [...savedViews ?? [], ...groups.map(({ id, name }) => ({ id, name, filters: { group: [id] } }))] : savedViews}
    viewsMenu={(!me.data || reads('saved_views:read')) && <SavedViewsPart query={filters} timezone={me.data?.timezone ?? 'UTC'} onApply={applyQuery} />}
    onQuery={applyQuery}
    onUpdate={(conversationId, changes) => update.mutateAsync({ conversationId, changes })}
    noticesFailed={Boolean(selected && opened.isError && mayTell(selected) && noticesOf(selected) === undefined)}
    onSetStatus={(conversationId, status, options) => update.mutateAsync({ conversationId, changes: options?.notify === false ? { status, notify: false } : { status } })}
    onAddTag={(conversationId, tagId) => addTag.mutateAsync({ conversationId, tagId })}
    onRemoveTag={(conversationId, tagId) => removeTag.mutateAsync({ conversationId, tagId })}
    onMessage={(kind, body, files, cc, seen, aiDraft, key, mentions) => sent.mutateAsync({ conversationId: selected!.id, kind, body, files, cc, seen, aiDraft, key, mentions })}
    otherList={mentionsMode ? { label: mentionMessages.mentions, content: <MentionsPane timezone={me.data?.timezone ?? 'UTC'} selectedConversation={activeID} /> } : undefined}
    onFindSent={(conversationId, key) => api.sentUnderKey(conversationId, key)} aiDrafts={reads('ai_assist:read') ? me.data?.ai_features?.draft : undefined}
    autofix={autofixPreviewOn() && config?.autofix?.available} aiTriage={me.data?.ai_features?.triage} ratings={me.data?.satisfaction?.enabled} onTriageApplied={() => void refresh()}
    savedReplies={savedReplies.data?.items} customerName={selected?.contact_name} agentName={agentSignatureName(me.data?.agent)}
    savedRepliesState={savedReplies.isPending ? 'loading' : savedReplies.isError ? 'failed' : 'ready'}
    // A new tab, so the draft and the files in this reply box stay where they are.
    onManageSavedReplies={() => { window.open('/settings/saved-replies', '_blank', 'noopener'); }}
    attachmentLimits={limits ? { bytes: limits.outgoing_attachments_bytes, files: limits.outgoing_attachments_files, warn: largeAttachmentWarning(emailChannel.data) } : undefined}
    defaultMailbox={sandbox ? undefined : defaultMailbox} replyMailbox={!sandbox && !refusal && selected && (!repliesVia || repliesVia.type === 'email') ? emailChannel.data : undefined}
    outboundNotice={outbound} replyRefusal={refusal} sendsFrom={sendsFrom} channelLabel={channelLabel} rowChannelLabel={rowChannelLabel} helpCenterLabel={helpCenterLabel} noReplies={removed || synced} outboundManage={synced ? can(me.data, 'imports:run') : undefined} outboundLink={synced ? '/settings/data' : via?.replies_via ? (channelNotice ? `/settings/channels/${via.replies_via.id}` : `/settings/channels/${via.replies_via.id}?tab=replies`) : undefined} deliveryNotice={retryError ? retryRefusalText(retryError) : draftNotice?.conversationId === selected?.id ? draftNotice?.text : undefined} filtered={filtered} nothingOpen={nothingOpen} loading={conversations.isPending || (checkAny && anyConversation.isPending)} refreshing={conversations.isFetching && !conversations.isPending}
    timelineLoading={Boolean(selected) && reads('messages:read') && timeline.isPending}
    conversationFailed={Boolean(activeID && !selected && opened.isError)} onRetryConversation={() => void opened.refetch()} onRetryTimeline={() => void restartQuery(client, ['messages', openID])}
    failed={conversations.isError && (conversations.error.message === 'API 410' ? 'results_refreshed' : true)} onRetry={() => void restartQuery(client, ['conversations', query])}
    currentAgentId={me.data?.agent?.id} onBulkUpdate={(ids, changes) => bulkUpdate.mutateAsync({ ids, changes })}
    onSpam={(ids, value) => spam.mutateAsync({ ids, spam: value })}
    canManage={can(me.data, 'ai_settings:update')} canManageChannels={can(me.data, 'channels:update')}
    onRetryDelivery={(messageId) => selected && retryDelivery.mutate({ conversationId: selected.id, messageId })}
    onCreateTag={(conversationId, name) => createTag.mutate({ conversationId, name })}
    replyDrafts={selectedDrafts} viewers={viewing}
    openViewers={presence.viewers} onReplyDraft={setWritingReply} onReplyEdited={presence.markEdited}
    onSendDraft={async (draft, edit) => {
      // The draft goes as a reply only if no reply came after the newest one on screen; one that did leaves
      // the draft waiting, shown in the timeline, to be read before sending again.
      const seen = timeline.data?.items.reduce((latest, item) => Math.max(latest, item.reply_number ?? 0), 0);
      try {
        // The draft's files go with it; edit.files names the ones the person kept when they dropped some.
        await api.createMessage(draft.conversation_id, 'outgoing', edit?.body ?? draft.text ?? '', [], edit?.cc ?? draft.cc ?? [], seen, draft.id, undefined,
          edit?.files);
      } catch (error) {
        if (!(error instanceof ReplyConflictError)) {
          setDraftNotice({ conversationId: draft.conversation_id, text: messages.draftRefused(error instanceof Error ? error.message : undefined) });
          throw error;
        }
        await afterDraft(draft.conversation_id);
        setDraftNotice({ conversationId: draft.conversation_id, text: error.newer.length > 0 && error.newer.every((reply) => reply.origin) ? messages.draftAfterImport : messages.draftAfterReply });
        return;
      }
      track('reply_draft_decided', { decision: 'sent' });
      setDraftNotice(undefined);
      await afterDraft(draft.conversation_id);
    }}
    onDiscardDraft={async (draft) => { await aiDraftApi.discard(draft.conversation_id, draft.id); setDraftNotice(undefined); track('reply_draft_decided', { decision: 'discarded' }); await afterDraft(draft.conversation_id); }}
    earlierDrafts={earlierDrafts}
    shadowDrafts={shadowDrafts}
    earlierDraftsNext={drafts.data?.next_before}
    onLoadOlderDrafts={openID ? async (before) => {
      const page = await aiDraftApi.list(openID, before);
      return { drafts: earlierWritten(page.items), next: page.next_before };
    } : undefined}
    onRestoreDraft={reads('ai_assist:create') ? async (draft) => { await aiDraftApi.restore(draft.conversation_id, draft.id); setDraftNotice(undefined); await afterDraft(draft.conversation_id); } : undefined}
    contactMatches={searchTerm.trim() && <ContactsPart render={(chunk) => <chunk.ContactMatches search={searchTerm} />} />}
    searchSignal={searchSignal} />
    {starting && <ContactsPart failed={<StartUnavailable onClose={() => setStarting(false)} />}
      render={(chunk) => <chunk.StartConversationWindow onClose={() => setStarting(false)} onStarted={openConversation} />} />}
  </PermissionsContext.Provider>;
}
