import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { Conversation, ConversationViewer, EmailChannelSettings, Message, MessageList, SavedReply, SavedView, SettableStatus, SetupProgress, SetupStepKey, SpamResult, TeamMember, Tag } from '../../api/schemas';
import type { Permissions } from '../../lib/can';
import { answerGoesToMailbox, MailSwitchLine } from './mail-switch';
import type { BulkConversationChanges, UpdateConversationRequest } from '../../api/client';
import { mayTellCustomers, noticesOf } from './status-tell';
import { ConversationList } from './conversation-list';
import type { SettingsTarget } from './conversation-list';
import { AITriageSlot } from './ai-triage-slot';
import { DetailsPanel } from './details-panel';
import { InboxFilters, placeOf } from './inbox-filters';

import { defaultStatus } from '../../lib/inbox-query';
import type { InboxQuery } from '../../lib/inbox-query';
import { narrowedInPlace, placeOnly } from '../../lib/inbox-scope';
import type { AttachmentLimits } from './attachment-picker';
import { ReplyComposer } from './reply-composer';
import { replyDraftPart } from './reply-draft-part';
import type { AIDraft } from './ai-draft-api';
import type { DraftEdit } from './reply-draft-card';
import { suggestedCc } from './suggested-cc';
import { TimelinePanel } from './timeline-panel';
import { resolveToastPart, useResolveToast } from './resolve-toast';
import { bulkBarPart } from './bulk-bar-part';
import { fieldsPart } from './fields/conversation-fields-part';
import { needsFields } from './fields/needs-fields';
import { usePhone } from '../../lib/use-phone';
import { askableTeammates } from './mention-match';
import { messageMovesPart } from './message-moves-part';
import { articleRequestPart } from './article-request-part';
import { Part, PartUnavailable } from '../../ui/lazy-part';
import { presenceViewPart } from './presence-part';
import { inboxStartPart } from './inbox-start-part';
import { messages } from '../../messages';
import { XIcon } from '../../ui/icons';

interface InboxPageProps {
  // The hosted cloud, where the server trusts a Cc line only on mail from the platform forwarder.
  hosted?: boolean;
  // The workspace whose unsent replies this browser keeps, one per conversation.
  workspaceId?: string;
  conversations?: Conversation[];
  selected?: Conversation;
  timeline?: Message[];
  // The rules that ran on it, from the messages read (the list row has none).
  timelineRules?: Pick<MessageList, 'arrival_rules' | 'time_rules'>;
  agents?: TeamMember[];
  tags?: Tag[];
  timezone?: string;
  onSelect?: (id: string) => void;
  // The address names a conversation: on a phone it takes the screen instead of the list, with onBack to return.
  threadOpen?: boolean;
  onBack?: () => void;
  // The filters of the list, as the address carries them, and a change to them.
  query?: InboxQuery;
  onQuery?: (query: InboxQuery) => void;
  // The saved views menu, offered in the list header while the list is narrowed (the route loads it lazily with its data).
  viewsMenu?: ReactNode;
  // The workspace's channels and saved views, which name the place the list is in (InboxFilters).
  channels?: Array<{ id: string; name: string }>;
  savedViews?: Array<Pick<SavedView, 'id' | 'name' | 'filters'>>;
  // seen is the newest reply number on screen when the reply was started.
  // key is the send's Idempotency-Key when the reply box keeps a draft (it is stored with the draft).
  // mentions (last) are the teammates a note asks.
  onMessage?: (kind: 'outgoing' | 'note', body: string, files?: File[], cc?: string[], seen?: number, aiDraft?: string, key?: string, mentions?: string[]) => void | Promise<unknown>;
  // Another list in the list column instead of the conversations (Mentions), with its name.
  otherList?: { label: string; content: ReactNode };
  // The workspace asks customers for a rating after a resolve (Settings → General).
  ratings?: boolean;
  // onFindSent says whether the send under key stored its message in the conversation.
  onFindSent?: (conversationId: string, key: string) => Promise<boolean>;
  // Reply drafts are on in the workspace; undefined until that is known (nothing is shown then).
  aiDrafts?: boolean;
  // Triage suggestions are on in the workspace.
  aiTriage?: boolean;
  // The server runs Autofix (/api/v1/config).
  autofix?: boolean;
  onTriageApplied?: () => void;
  attachmentLimits?: AttachmentLimits;
  savedReplies?: SavedReply[];
  // The names the composer fills into a saved reply: the selected customer and the signed-in agent.
  customerName?: string;
  agentName?: string;
  onManageSavedReplies?: () => void;
  savedRepliesState?: 'loading' | 'failed' | 'ready';
  // A details change settles when the server answered and rejects when it refused (the details say so).
  onUpdate?: (conversationId: string, value: UpdateConversationRequest) => void | Promise<unknown>;
  // Changes one conversation's status and settles when the server answered: the thread header and Send and resolve.
  // notify false sets it without telling the customer in their chat.
  // The open chat conversation's statuses that would tell could not be read.
  noticesFailed?: boolean;
  onSetStatus?: (conversationId: string, status: SettableStatus, options?: { notify?: boolean }) => Promise<unknown>;
  // Files conversations in Spam (true) or takes them out where they were (false), with their senders.
  onSpam?: (ids: string[], spam: boolean) => Promise<SpamResult>;
  onAddTag?: (conversationId: string, tagId: string) => void | Promise<unknown>;
  onRemoveTag?: (conversationId: string, tagId: string) => void | Promise<unknown>;
  onCreateTag?: (conversationId: string, name: string) => void;
  // How many conversations each status holds under the other filters: the status picker's numbers.
  statusCounts?: { open: number; pending: number; resolved: number; closed: number; spam: number };
  // The order Due first gives the list, as the server answered it: waiting_longest while reply targets are off.
  dueSort?: string;
  page?: number;
  hasNextPage?: boolean;
  // pageSize is the page length the list asked for, to number the conversations of a later page.
  pageSize?: number;
  onPage?: (page: number) => void;
  onRetryDelivery?: (messageId: string) => void;
  outboundNotice?: string;
  // sendsFrom names the channel a reply leaves from, when the workspace has more than one it could be.
  sendsFrom?: string;
  // channelLabel names the channel of a conversation where the workspace has two of its type.
  channelLabel?: (conversation: Conversation) => string | undefined;
  // helpCenterLabel names the help center the open conversation came through, where the workspace has two.
  helpCenterLabel?: string;
  // rowChannelLabel names it on the list's rows; the route leaves it out where the list is one channel.
  rowChannelLabel?: (conversation: Conversation) => string | undefined;
  // outboundLink is where Open Settings in that notice leads: the channel that cannot send.
  outboundLink?: SettingsTarget;
  // noReplies: the conversation's channel was removed, so the composer sends notes only.
  noReplies?: boolean;
  // replyRefusal: the trial would refuse a reply now; the notice above the box says why and Send reply is off.
  replyRefusal?: Conversation['trial_reply_refusal'];
  // deliveryNotice explains a refused retry of a failed delivery.
  deliveryNotice?: string;
  filtered?: boolean;
  nothingOpen?: boolean;
  loading?: boolean;
  refreshing?: boolean;
  timelineLoading?: boolean;
  conversationFailed?: boolean;
  onRetryConversation?: () => void;
  onRetryTimeline?: () => void;
  // results_refreshed: the list of a results number whose snapshot is no longer kept (410).
  failed?: boolean | 'results_refreshed';
  onRetry?: () => void;
  canManage?: boolean;
  // canManageChannels: the person may change channels (channels:update): the links into a channel's settings.
  canManageChannels?: boolean;
  // outboundManage: the person may open outboundLink, when it is not a channel's settings (canManageChannels otherwise).
  outboundManage?: boolean;
  currentAgentId?: string;
  // onBulkUpdate resolves when every listed conversation changed, and rejects when none did.
  onBulkUpdate?: (ids: string[], changes: BulkConversationChanges) => Promise<unknown>;
  // Reply drafts AI agents left on the selected conversation, and the conversations that have one.
  replyDrafts?: AIDraft[];
  // Written drafts a newer one replaced, or that expired or were discarded: they can come back.
  earlierDrafts?: AIDraft[];
  // The automatic drafts a person decided on: the timeline marks what AI would have done with each.
  shadowDrafts?: AIDraft[];
  earlierDraftsNext?: string | null;
  onLoadOlderDrafts?: (before: string) => Promise<{ drafts: AIDraft[]; next: string | null }>;
  draftConversationIds?: ReadonlySet<string>;
  // viewers are the others who have a conversation open now, by conversation id.
  viewers?: ReadonlyMap<string, ConversationViewer[]>;
  // The others who have the open conversation in front of them now.
  openViewers?: ConversationViewer[];
  // The composer reports a reply being written (never its text), for the others to see.
  onReplyDraft?: (writing: boolean) => void;
  onReplyEdited?: () => void;
  onSendDraft?: (draft: AIDraft, edit?: DraftEdit) => Promise<unknown>;
  onDiscardDraft?: (draft: AIDraft) => Promise<unknown>;
  onRestoreDraft?: (draft: AIDraft) => Promise<unknown>;
  // Customers whose name or email matches the search, shown under the filters (contact-matches.tsx).
  contactMatches?: ReactNode;
  // Raised each time Search in the sidebar asks for the search box; the box then takes the focus.
  searchSignal?: number;
  onTestMessage?: () => Promise<unknown>;
  // What the centre pane of a brand-new workspace needs to offer the next step (inbox-start.tsx). Until the setup
  // progress and the session are read the pane stays as it is, so nothing that could change shows first.
  start?: { setup?: SetupProgress; me?: Permissions; step?: SetupStepKey; admins?: readonly string[] };
  // The default email channel's settings: until customer mail arrives through its mailbox, a line under the
  // title says new mail still reaches the old help desk.
  defaultMailbox?: EmailChannelSettings;
  // After a resolve (#269): opens `to` in place of `from` without a new history entry, and reads the list as it is
  // now (the route reads its cache, which a resolve refreshed before it settles). Without onAdvance a resolve stays.
  onAdvance?: (from: string, to: string) => void;
  rowsNow?: () => string[] | undefined;
  // Asks for a conversation's messages before it opens: the one a resolve is about to open.
  onPrefetch?: (id: string) => void;
  // The settings of the email channel the open conversation's replies leave from; undefined for another type.
  replyMailbox?: EmailChannelSettings;
}

// ShownCount is how many conversations the list shows. One page shows its count; with more pages a bare
// "50" reads as the total, so it shows the range of this page instead ("1–50", "51–75").
function ShownCount({ count, page, pageSize, more }: { count: number; page: number; pageSize: number; more: boolean }) {
  if (page === 1 && !more) return <span>{count}</span>;
  const first = count === 0 ? 0 : (page - 1) * pageSize + 1;
  const last = (page - 1) * pageSize + count;
  return <span><span aria-hidden="true">{`${first}–${last}`}</span><span className="sr-only">{messages.inboxShown(first, last)}</span></span>;
}

// What a bulk change says once done: a status that may have told customers in a chat says so, with the
// server's count when it gives one.
function bulkSaid(count: number, changes: BulkConversationChanges, rows: Conversation[], result: unknown, ratings: boolean) {
  if (!changes.status || changes.notify === false || !mayTellCustomers(rows)) return messages.bulkUpdated(count);
  const told = result && typeof result === 'object' && 'told' in result && typeof result.told === 'number' ? result.told : undefined;
  return told === undefined ? `${messages.bulkUpdated(count)}.${messages.bulkMayHaveTold}` : messages.customersTold(count, changes.status, told, ratings);
}

export function InboxPage({ hosted = false, workspaceId, conversations = [], selected, threadOpen = false, onBack, timeline = [], timelineRules, agents = [], tags = [], timezone = 'UTC', attachmentLimits, savedReplies, customerName, agentName, onManageSavedReplies, savedRepliesState, onSelect, query = {}, onQuery, viewsMenu, channels, savedViews, onMessage, onUpdate, onSetStatus, onSpam, noticesFailed = false, onAddTag, onRemoveTag, onCreateTag, statusCounts, dueSort, page = 1, hasNextPage = false, pageSize = 50, onPage, onRetryDelivery, outboundNotice, sendsFrom, channelLabel, rowChannelLabel = channelLabel, helpCenterLabel, outboundLink = '/settings/channels/type/email?tab=replies', noReplies, replyRefusal, deliveryNotice, filtered, nothingOpen, loading, refreshing, timelineLoading, conversationFailed, onRetryConversation, onRetryTimeline, failed, onRetry, canManage, canManageChannels = false, outboundManage = canManageChannels, currentAgentId, onBulkUpdate, replyDrafts = [], earlierDrafts = [], shadowDrafts, earlierDraftsNext, onLoadOlderDrafts, draftConversationIds, viewers, openViewers, onReplyDraft, onReplyEdited, onSendDraft, onDiscardDraft, onRestoreDraft, contactMatches, searchSignal = 0, onTestMessage, start, defaultMailbox, onAdvance, rowsNow, onPrefetch, replyMailbox, aiDrafts, aiTriage = false, onTriageApplied, onFindSent, autofix = false, otherList, ratings = false }: InboxPageProps) {
  // Below the three-pane width the details panel opens as a drawer instead of a column.
  // Where this browser keeps the unsent text: known once the workspace and agent load, which may be after
  // the conversation on a reload. The composer is remounted when it arrives, so it reads the kept draft.
  // The people a private note can ask by typing @: the active teammates, never the writer.
  const teammates = useMemo(() => askableTeammates(agents, currentAgentId), [agents, currentAgentId]);
  const draftKey = selected && workspaceId && currentAgentId ? `${workspaceId}:${currentAgentId}:${selected.id}` : undefined;
  const latestCustomerMessage = useMemo(() => [...timeline].reverse().find((item) => item.kind === 'incoming')?.id, [timeline]);
  const [detailsOpen, setDetailsOpen] = useState(false);
  // The details' AI triage card says when its suggestion has a part nobody accepted yet.
  const [triageWaiting, setTriageWaiting] = useState(false);
  // Clearing from the empty list returns to the Open view and puts focus back on the search box.
  const [cleared, setCleared] = useState(0);
  // Clear filters keeps the place: a channel list stays on its channel.
  const clearFilters = () => { setCleared((current) => current + 1); onQuery?.(placeOnly(query)); };
  const focusSignal = cleared + searchSignal;
  const detailsToggle = useRef<HTMLButtonElement>(null);
  const listPane = useRef<HTMLElement>(null);
  const [checked, setChecked] = useState<ReadonlySet<string>>(new Set());
  const [bulkBusy, setBulkBusy] = useState(false);
  const [bulkFailed, setBulkFailed] = useState(false);
  // A bulk status change held back by a needed field (#443): the card under the bar takes over.
  const [bulkStop, setBulkStop] = useState<{ error: unknown; ids: string[]; changes: BulkConversationChanges }>();
  const [bulkNotice, setBulkNotice] = useState('');
  const selectAll = useRef<HTMLInputElement | null>(null);
  // The bar unmounts when the selection clears, so focus returns to the list once it has rendered.
  const [refocus, setRefocus] = useState(0);
  useEffect(() => {
    if (refocus > 0) listPane.current?.focus();
  }, [refocus]);
  // Only rows still on the page count: a filter, a page change or a refetch can remove ticked rows.
  const checkedIds = conversations.filter((item) => checked.has(item.id)).map((item) => item.id);
  const changeSelection = (next: Set<string>) => { setChecked(next); setBulkFailed(false); setBulkStop(undefined); setBulkNotice(''); };
  // The row ticked or unticked last: a shift-click runs from it.
  const anchor = useRef<string | undefined>(undefined);
  const toggle = (id: string, range = false) => {
    const next = new Set(checkedIds);
    const on = !next.has(id);
    const order = conversations.map((item) => item.id);
    const from = range && anchor.current ? order.indexOf(anchor.current) : -1;
    const to = order.indexOf(id);
    const span = from === -1 ? [id] : order.slice(Math.min(from, to), Math.max(from, to) + 1);
    for (const each of span) {
      if (on) next.add(each);
      else next.delete(each);
    }
    anchor.current = id;
    changeSelection(next);
  };
  const toggleAll = (on: boolean) => changeSelection(new Set(on ? conversations.map((item) => item.id) : []));
  const endSelection = () => { changeSelection(new Set()); setRefocus((count) => count + 1); };
  // The AI drafts' chunk, asked for at once: it is there before the drafts are.
  useEffect(() => { replyDraftPart.preload(); }, []);
  // The bar comes with its own chunk, asked for once the list has rows, so the first tick shows it at once.
  const hasRows = conversations.length > 0;
  useEffect(() => { if (hasRows && onBulkUpdate) bulkBarPart.preload(); }, [hasRows, onBulkUpdate]);
  const allChecked = conversations.length > 0 && checkedIds.length === conversations.length;
  useEffect(() => {
    if (selectAll.current) selectAll.current.indeterminate = checkedIds.length > 0 && !allChecked;
  });
  // While rows are ticked, select all and the actions take the place of the status and the order; when the count and the
  // actions do not fit on one line, the actions take a second line.
  const selection = checkedIds.length > 0 && <div className="select-all" data-active>
    <label><input type="checkbox" ref={selectAll} checked={allChecked} onChange={(event) => toggleAll(event.target.checked)} />
      <span className="sr-only">{messages.selectAllOnPage}</span></label>
    <Part part={bulkBarPart} failed={<PartUnavailable />} render={({ BulkActionBar }) => <BulkActionBar ratings={ratings} selected={conversations.filter((item) => checked.has(item.id))} total={conversations.length} agents={agents} tags={tags} currentAgentId={currentAgentId}
      busy={bulkBusy} onApply={(changes, said) => void applyBulk(changes, said)} onSpam={onSpam && ((spam) => void applySpam(checkedIds, spam))} onClear={endSelection} />} />
  </div>;
  const applyBulk = async (changes: BulkConversationChanges, said?: (result: unknown) => string) => {
    if (!onBulkUpdate || bulkBusy) return;
    const ids = checkedIds;
    setBulkBusy(true);
    setBulkFailed(false);
    setBulkStop(undefined);
    setBulkNotice('');
    try {
      const result = await onBulkUpdate(ids, changes);
      setChecked(new Set());
      setBulkNotice(bulkSaid(ids.length, changes, conversations.filter((item) => checked.has(item.id)), result, ratings) + (said?.(result) ?? ''));
      setRefocus((count) => count + 1);
    } catch (error) {
      if (needsFields(error)) setBulkStop({ error, ids, changes });
      else setBulkFailed(true);
    } finally {
      setBulkBusy(false);
    }
  };
  // What the last Spam or Not spam did, with Undo after a move into Spam (Undo is Not spam for the same ones).
  const [spamToast, setSpamToast] = useState<{ text: string; undo?: string[] }>();
  const [spamFailed, setSpamFailed] = useState(false);
  const applySpam = async (ids: string[], spam: boolean) => {
    if (!onSpam || bulkBusy || ids.length === 0) return;
    setBulkBusy(true);
    setSpamFailed(false);
    setBulkNotice('');
    try {
      const result = await onSpam(ids, spam);
      const senders = result.senders.map((sender) => sender.email || sender.name);
      setChecked(new Set());
      setSpamToast(spam ? { text: messages.movedToSpam(ids.length, senders), undo: ids } : { text: messages.movedOutOfSpam(ids.length, senders) });
    } catch {
      setSpamFailed(true);
    } finally {
      setBulkBusy(false);
    }
  };
  // What the open conversation's reply box holds unsent: the header's Resolve then stays on it (#269).
  const [unsent, setUnsent] = useState(false);
  const phone = usePhone();
  const rowsRef = useRef(conversations);
  rowsRef.current = conversations;
  const rows = useCallback(() => rowsNow?.() ?? rowsRef.current.map((item) => item.id), [rowsNow]);
  // The next conversation skips one a teammate is writing a reply in (the person themselves in another tab is no teammate).
  const writingThere = (id: string) => viewers?.get(id)?.some((viewer) => viewer.writing && viewer.agent_id !== currentAgentId) ?? false;
  // The conversation a resolve or its Undo opened gets the focus where J puts it: its row beside the list, so J, K and R
  // keep working; on a phone, where the list is hidden, the thread's heading.
  const [focusTo, setFocusTo] = useState<string>();
  const advance = onAdvance && !otherList ? (from: string, to: string) => { setFocusTo(to); onAdvance(from, to); } : undefined;
  const { setStatus, resolvedFromDetails, resolvePressed, view: toastState } = useResolveToast(selected, onSetStatus, timezone, {
    skip: writingThere, rows, onAdvance: advance, onPrefetch, unsent, onBack: phone && threadOpen ? onBack : undefined,
    statusOf: (id) => conversations.find((item) => item.id === id)?.status });
  useEffect(() => {
    if (!focusTo || selected?.id !== focusTo) return;
    setFocusTo(undefined);
    const row = phone ? undefined : listPane.current?.querySelector<HTMLElement>(`[data-conversation-id="${focusTo}"] .conversation-row`);
    if (row) { row.focus(); row.scrollIntoView?.({ block: 'nearest' }); return; }
    document.querySelector<HTMLElement>('.timeline-panel .timeline-header h2')?.focus();
  }, [focusTo, selected?.id, phone, conversations]);
  // What Resolve and Send and resolve do next, said before the press.
  const inList = Boolean(advance && selected);
  // Another row to go to, or one a full page brings up from the next page.
  const nextExists = hasNextPage || conversations.some((item) => item.id !== selected?.id && !writingThere(item.id));
  const afterResolve = !inList ? undefined : nextExists ? 'next' as const : 'last' as const;
  const resolveTip = !inList ? undefined : unsent ? messages.resolveStayTip : nextExists ? messages.resolveNextTip : messages.resolveLastTip;
  // The details' Status menu resolves in place; the toast then offers the next conversation.
  const updateFromDetails = onUpdate && ((conversationId: string, changes: UpdateConversationRequest) => {
    const before = selected;
    // The list as it was: the one read again after the change may no longer hold the conversation.
    const listed = rows();
    const done = onUpdate(conversationId, changes);
    if (changes.status === 'resolved' && before?.id === conversationId && before.status !== 'resolved') {
      void Promise.resolve(done).then((result) => resolvedFromDetails(before, changes.notify === false ? { notify: false } : undefined, result, listed), () => undefined);
    }
    return done;
  });
  const resolveToast = toastState && <Part part={resolveToastPart} failed={<PartUnavailable />} render={(part) => <part.ResolveToast state={toastState} />} />;
  const listToasts = <div className="list-toasts">{!phone && resolveToast}{spamToast && <div role="status" aria-label={messages.spam} className="spam-toast"><span>{spamToast.text}</span>
    {spamToast.undo && <button type="button" className="link-action" disabled={bulkBusy} onClick={() => void applySpam(spamToast.undo ?? [], false)}>{messages.undo}</button>}
    <button type="button" className="icon-button" aria-label={messages.dismiss} onClick={() => setSpamToast(undefined)}><XIcon /></button></div>}</div>;
  const copied = useMemo(() => suggestedCc(timeline, { hosted }), [timeline, hosted]);
  // A refusal under a long timeline (a phone) is brought on screen with the reply drafts below it, whose
  // buttons are the next step, not left below the screen.
  const deliveryRef = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    const notice = deliveryRef.current;
    if (!deliveryNotice || !notice) return;
    const drafts = notice.parentElement?.querySelectorAll('.reply-draft');
    // The code comes with the presence chunk, which an open conversation has loaded already.
    let stop = () => {};
    let gone = false;
    void import('./presence-view').then(({ keepInView }) => { if (!gone) stop = keepInView(notice, drafts?.[drafts.length - 1] ?? notice); });
    return () => { gone = true; stop(); };
  }, [deliveryNotice]);
  // The newest reply on screen; unknown while the timeline loads, so nothing is checked against a guess.
  const latestReply = useMemo(() => timeline.reduce((latest, item) => Math.max(latest, item.reply_number ?? 0), 0), [timeline]);
  const agentNames = useMemo(() => new Map(agents.map((agent) => [agent.id, agent.display_name || agent.email])), [agents]);
  const closeDetails = () => { setDetailsOpen(false); (detailsToggle.current ?? listPane.current)?.focus(); };
  // The drawer belongs to one conversation: a new selection or none closes it. Without a toggle left
  // to return to, focus goes to the list pane instead of falling back to the page.
  useEffect(() => {
    if (detailsOpen && !selected) listPane.current?.focus();
    setDetailsOpen(false);
    // Only a change of selection closes it, so the effect lists the id and not the open state.
  }, [selected?.id]);
  // Past the three-pane width the drawer button is hidden, so an open drawer would strand focus.
  useEffect(() => {
    const wide = window.matchMedia?.('(min-width: 80rem)');
    if (!wide) return;
    const onChange = (event: { matches: boolean }) => { if (event.matches) setDetailsOpen(false); };
    wide.addEventListener('change', onChange);
    return () => wide.removeEventListener('change', onChange);
  }, []);
  // With nothing open the thread pane says why in one line; a reply box and details would belong to no one. A
  // conversation named by the address is on its way (or failed) and says nothing yet; a mention opens its
  // conversation beside the Mentions list.
  // An empty list where nothing but the place (a channel, a saved view) and the status narrow it is caught up there: it
  // says so for that place and status, never that filters match nothing.
  const place = placeOf(query, channels, savedViews);
  const placeName = place.view || place.channel ? place.title || undefined : undefined;
  const emptyListText = page === 1 && (place.view || !narrowedInPlace(query)) && (place.view || place.channel || (query.status ?? defaultStatus) !== defaultStatus)
    ? messages.noConversationsIn(query.status ?? defaultStatus, placeName) : undefined;
  // A workspace with no conversation yet, its list loaded: the list says so and the centre pane offers the next step.
  // A failed or loading list, a filter, a caught-up Open view or a later page is never taken for one.
  const brandNew = !otherList && conversations.length === 0 && !filtered && !nothingOpen && !loading && !failed && page === 1;
  // The pane's chunk loads as soon as the list is empty with nothing open; until it is there (and the setup is read) the pane keeps
  // "Nothing to open here.", so the next step replaces it in one move.
  const startChunk = inboxStartPart.use(brandNew && !selected && !threadOpen);
  const startWith = start?.setup && start.me ? { ...start, setup: start.setup, me: start.me } : undefined;
  const starting = brandNew && startWith !== undefined && !selected && !threadOpen && !conversationFailed && startChunk.status !== 'loading';
  const emptyText = selected || threadOpen || conversationFailed ? undefined
    : otherList ? messages.selectConversation : loading || failed ? undefined : messages.nothingToOpen;
  return (
    <main className="inbox-shell" data-view={threadOpen ? 'thread' : 'list'} data-details-open={detailsOpen} data-start={starting || undefined}>
      {/* The resolve toast is said from here: always in the page and never moved with the width, so it is never missed.
          Live regions without a role, as the bulk line: an idle inbox exposes no status and no alert. */}
      <p aria-live="polite" className="sr-only resolve-said">{toastState && <Part part={resolveToastPart} render={(part) => part.said(toastState)} />}</p>
      <p aria-live="assertive" className="sr-only resolve-alert">{toastState && <Part part={resolveToastPart} render={(part) => part.alerted(toastState)} />}</p>
      {otherList ? <section className="list-pane panel" ref={listPane} tabIndex={-1} aria-label={otherList.label}>
        <h1 className="sr-only">{otherList.label}</h1>{otherList.content}{listToasts}</section>
      : <section className="list-pane panel" ref={listPane} tabIndex={-1} aria-label={messages.conversationList}
        onKeyDown={(event) => { if (event.key === 'Escape' && checkedIds.length > 0 && !event.defaultPrevented && !bulkBusy) endSelection(); }}>
        <header>
          {/* The top bar shows the page's name and the sidebar starts a conversation, so the list starts with its tabs.
              The heading and the count of this page stay for screen readers. */}
          <div className="list-title sr-only"><h1>{messages.inbox}</h1><ShownCount count={conversations.length} page={page} pageSize={pageSize} more={hasNextPage} /></div>
          <MailSwitchLine settings={defaultMailbox} canManageChannels={canManageChannels} />
          <div className="list-head">
            <InboxFilters query={query} onChange={onQuery} tags={tags} agents={agents} currentAgentId={currentAgentId} timezone={timezone} conversations={conversations} focusSignal={focusSignal}
              views={viewsMenu} selection={selection || undefined} dueSort={dueSort} channels={channels} savedViews={savedViews}
              counts={statusCounts ? { ...statusCounts, all: statusCounts.open + statusCounts.pending + statusCounts.resolved + statusCounts.closed }
                // A search asks for no counts (they would search twice); one page of results counts its own tab.
                : query.search && page === 1 && !hasNextPage && !loading ? { [query.status ?? 'all']: conversations.length } : undefined} />
          </div>
          {bulkFailed && <p role="alert" className="error-copy bulk-message">{messages.bulkUpdateFailed}</p>}
          {spamFailed && <p role="alert" className="error-copy bulk-message">{messages.spamFailed}</p>}
          {bulkStop && <Part part={fieldsPart} render={({ BulkStop }) => <BulkStop {...bulkStop} run={onBulkUpdate!} select={setChecked} open={onSelect} />} />}
          {query.status === 'spam' && <p className="spam-note">{messages.spamNote}</p>}
          {/* A live region without role="status": it is mounted before the first result so screen readers
              announce it, while an idle inbox still exposes no status. */}
          <p aria-live="polite" className="bulk-message">{bulkNotice}</p>
          {contactMatches}
        </header>
        <ConversationList items={conversations} channelLabel={rowChannelLabel} selectedId={selected?.id} timezone={timezone} onSelect={onSelect}
          page={page} hasNextPage={hasNextPage} onPage={onPage} filtered={filtered} nothingOpen={nothingOpen} loading={loading} refreshing={refreshing}
          failed={failed} onRetry={onRetry} onClearFilters={narrowedInPlace(query) ? clearFilters : undefined} emptyText={emptyListText}
          checkedIds={checked} onToggle={toggle} draftIds={draftConversationIds} viewers={viewers}
          grouped={query.sort === 'updated_desc'} brandNew={brandNew} />
        {listToasts}
      </section>}
      <div className="conversation-center panel">
        {starting && startWith ? (startChunk.status === 'ready' ? <startChunk.module.InboxStart {...startWith} onTestMessage={onTestMessage} /> : <PartUnavailable />)
        : <TimelinePanel currentAgentId={currentAgentId} noticesFailed={noticesFailed} canManageChannels={canManageChannels} conversation={selected} channelLabel={selected && channelLabel?.(selected)} helpCenterLabel={helpCenterLabel} items={timeline} rules={timelineRules} onBack={threadOpen ? onBack : undefined}
          afterFirstCustomerMessage={aiTriage && selected ? <AITriageSlot placement="timeline" conversationId={selected.id} assigneeId={selected.assignee_id ?? null} tags={tags} agents={agents} onApplied={() => onTriageApplied?.()}
            currentAgentId={currentAgentId} timezone={timezone} canManage={canManage} /> : undefined} loading={timelineLoading} loadFailed={conversationFailed} onRetryLoad={onRetryConversation} onRetryTimeline={onRetryTimeline} emptyText={emptyText} timezone={timezone} onRetryDelivery={onRetryDelivery} agentNames={agentNames}
          before={selected && <Part part={messageMovesPart} render={(part) => <part.MessageMovesLog key={selected.id} conversation={selected} timeline={timeline}
            timezone={timezone} currentAgentId={currentAgentId} agentNames={agentNames} />} />}
          messageLabel={selected && ((item) => item.kind === 'incoming' && <Part part={messageMovesPart} render={(part) => <part.MessageIntakeLabel conversation={selected} message={item} />} />)}
          shadowDrafts={shadowDrafts}
          checkNext={selected && query.ai_to_check ? checkNextOf(conversations, selected.id, onSelect, onBack) : undefined}
          messageNote={selected && ((item) => item.kind === 'incoming' && <Part part={messageMovesPart} render={(part) => <part.MessageIntakeWhy conversation={selected} message={item} timezone={timezone} />} />)}
          messageMenu={selected && ((item) => item.kind === 'incoming' ? <Part part={messageMovesPart} render={(part) => <part.MessageMoveMenu conversation={selected} message={item} timeline={timeline} timezone={timezone} />} />
            : item.kind === 'outgoing' && !item.notice_kind && <Part part={articleRequestPart} render={(part) => <part.MakeArticleMenu conversation={selected} message={item} />} />)}
          headerActions={selected && <Part part={articleRequestPart} render={(part) => <part.RequestArticleButton key={selected.id} conversation={selected} timeline={timeline} />} />}
          viewers={openViewers} onSetStatus={setStatus} resolveTip={resolveTip}
          onSpam={selected && onSpam ? (spam) => applySpam([selected.id], spam) : undefined} detailsOpen={detailsOpen} suggestionWaiting={aiTriage && triageWaiting} detailsToggleRef={detailsToggle} onToggleDetails={() => (detailsOpen ? closeDetails() : setDetailsOpen(true))} autofix={autofix} />}
        <div className="toast-slot">{phone && resolveToast}</div>
        {selected && <>
          {outboundNotice && <p role="status" className="composer-notice"><span className="composer-notice-text" title={outboundNotice}>{outboundNotice}</span>
            {outboundManage && <> <a className="link-action" href={outboundLink}>{messages.openSettings}</a></>}</p>}
          {replyRefusal && <Part part={presenceViewPart} render={(view) => <view.TrialReplyNotice refusal={replyRefusal} settingsHref={outboundLink} />} />}
          {sendsFrom && <p className="composer-from">{sendsFrom}</p>}
          {/* A visitor in the live chat answers in the chat, not by email: the line waits until they leave (#124). */}
          {answerGoesToMailbox(replyMailbox) && <Part part={presenceViewPart} render={(view) => <view.UnlessInLiveChat conversationId={selected.id}><p className="composer-from">{messages.answerGoesToMailbox}</p></view.UnlessInLiveChat>} />}
          {deliveryNotice && <p role="alert" className="composer-notice" ref={deliveryRef}>{deliveryNotice}</p>}
          <Part part={replyDraftPart} failed={replyDrafts.length > 0 || earlierDrafts.length > 0 ? <PartUnavailable /> : null} render={({ ReplyDraftCard, EarlierDrafts }) => <>
            {replyDrafts.map((draft) => <ReplyDraftCard key={draft.id} draft={draft} customer={customerName} refused={Boolean(replyRefusal)}
              onSend={(edit) => onSendDraft?.(draft, edit) ?? Promise.resolve()} onDiscard={() => onDiscardDraft?.(draft) ?? Promise.resolve()} />)}
            {/* Its own key: the composer's falls back to the conversation id, and twins make React duplicate a node. */}
            <EarlierDrafts key={`earlier:${selected.id}`} drafts={earlierDrafts} timezone={timezone} onRestore={onRestoreDraft} nextBefore={earlierDraftsNext} onLoadOlder={onLoadOlderDrafts} />
          </>} />
          {/* One composer per conversation: its draft and refusal belong to the customer it was written for. */}
          <ReplyComposer key={draftKey ?? selected.id} noReplies={noReplies} refused={Boolean(replyRefusal)} draftKey={draftKey} liveChatFor={selected.channel === 'help_chat' ? selected.id : undefined} onSubmit={onMessage} attachmentLimits={attachmentLimits} suggestedCc={copied}
            latestReplyNumber={!timelineLoading ? latestReply : undefined} timezone={timezone}
            latestCustomerMessage={latestCustomerMessage}
            savedReplies={savedReplies} customerName={customerName} agentName={agentName} onManageSavedReplies={onManageSavedReplies} savedRepliesState={savedRepliesState}
            canManage={canManage} onReplyDraft={onReplyDraft} onReplyEdited={onReplyEdited}
            // Send and resolve is offered while there is something to resolve; a resolved or closed one is reopened from the header.
            onResolve={setStatus && (selected.status === 'open' || selected.status === 'pending') ? () => setStatus('resolved', undefined, 'send') : undefined}
            afterResolve={afterResolve} onUnsentChange={setUnsent} onResolvePress={resolvePressed}
            resolveTells={noticesOf(selected)?.includes('resolved') ? selected.channel_ref?.name ?? messages.theChannel : undefined}
            aiDraftsFor={aiDrafts ? selected.id : undefined} aiDraftsOff={aiDrafts === false} agentId={currentAgentId}
            findSent={onFindSent ? (key) => onFindSent(selected.id, key) : undefined} teammates={teammates} macroFor={selected.id} helpCenter={selected.help_center} />
        </>}
      </div>
      {selected && <DetailsPanel autofix={autofix} conversation={selected} timezone={timezone} agents={agents} tags={tags} onUpdate={updateFromDetails} aiTriage={aiTriage} onTriageApplied={onTriageApplied} currentAgentId={currentAgentId} canManage={canManage} onTriageWaiting={setTriageWaiting}
        onAddTag={onAddTag} onRemoveTag={onRemoveTag} onCreateTag={onCreateTag} onClose={detailsOpen ? closeDetails : undefined}
        onShowContactConversations={onQuery ? (contact) => onQuery({ contact, status: 'all' }) : undefined}
        onShowOrganizationConversations={onQuery ? (organization) => onQuery({ organization, status: 'all' }) : undefined} />}
    </main>
  );
}

// In the "AI sent · to check" list, after a check: the next row to open, or the way back once none is left.
function checkNextOf(rows: Conversation[], openID: string, onSelect?: (id: string) => void, onBack?: () => void) {
  const rest = rows.filter((row) => row.id !== openID);
  return { left: rest.length, onNext: () => { if (rest[0]) onSelect?.(rest[0].id); }, onBack };
}
