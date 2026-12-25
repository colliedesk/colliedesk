import { Fragment, useCallback, useId, useMemo, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import type { Conversation, ConversationViewer, Message, MessageList, SettableStatus } from '../../api/schemas';
import { messages } from '../../messages';
import { BanIcon, CheckCircleIcon, CheckIcon, ChevronLeftIcon, CircleDotIcon, ClockIcon, CopyIcon, PanelRightIcon, RotateCcwIcon } from '../../ui/icons';
import { formatDate, stampTitle, zoneSuffix } from '../../lib/format-date';
import { CopyButton } from '../settings/copy-button';
import { Part } from '../../ui/lazy-part';
import { ActionMenu } from './action-menu';
import { MessageItem } from './message-item';
import { useNewestInView } from './newest-in-view';
import { mediaKind } from './media-kind';
import type { GalleryItem } from './media-kind';
import { mediaViewerPart } from './media-part';
import { chatNoticesOf, mayTell, noticesOf, ratingOf } from './status-tell';
import { presenceViewPart } from './presence-part';
import { ownRef } from './conversation-ref';
import { slaMark, slaOf } from '../../lib/sla';
import { useMinuteNow } from '../../lib/use-now';
import { AutofixStrip } from '../autofix/autofix-slot';
import { useHolds } from '../../lib/permissions-context';
import { LoadingStatus } from '../../ui/loading-status';
import { TimelineSkeleton } from './inbox-skeletons';
import type { AIDraft } from './ai-draft-api';
import { autoAnswerPart } from './auto-answer-part';
import { satisfactionPart } from './satisfaction-part';
import { RuleEventSlot, ruleEventPlaces } from './rule-events';
import { needsFields } from './fields/needs-fields';

interface TimelinePanelProps {
  conversation?: Conversation;
  // The rules that ran on it as the messages read says them; the conversation's own (its detail) when that has none.
  rules?: Pick<MessageList, 'arrival_rules' | 'time_rules'>;
  // The conversation's channel, named where the workspace has two of its type.
  channelLabel?: string;
  // The help center it came through ("via Hardware"), where the workspace has two.
  helpCenterLabel?: string;
  items: Message[];
  // Shown after the first customer message: what AI suggested or applied for it.
  afterFirstCustomerMessage?: ReactNode;
  loading?: boolean;
  // The ticket an address names could not be loaded: say so, and offer to try again. 'not_found' (a 404) says
  // it is not there and leads back to the inbox; asking again would get the same answer.
  loadFailed?: boolean | 'not_found';
  onRetryLoad?: () => void;
  // Sends the messages request again when it is slow to arrive.
  onRetryTimeline?: () => void;
  // With no conversation open, nothing loading and nothing failed: the one line the pane shows instead.
  emptyText?: string;
  timezone: string;
  onRetryDelivery?: (messageId: string) => void;
  detailsOpen?: boolean;
  // An AI triage suggestion waits in the details, which a narrow screen hides behind the toggle.
  suggestionWaiting?: boolean;
  onToggleDetails?: () => void;
  // Shown first among the header's actions: Request article.
  headerActions?: ReactNode;
  detailsToggleRef?: RefObject<HTMLButtonElement | null>;
  // Team member names by id, to name the person who approved a reply an AI agent drafted.
  agentNames?: ReadonlyMap<string, string>;
  // Opens the customer's page: every conversation they had, newest first.
  // The others who have this conversation open now, and whether one is writing a reply.
  viewers?: ConversationViewer[];
  // Changes the status from the header: Resolve while it is open or pending, Reopen once resolved or closed.
  // notify false sets it without telling the customer (their chat channel's status notice).
  onSetStatus?: (status: SettableStatus, options?: { notify?: boolean }) => Promise<unknown>;
  // What Resolve does next (#269): opens the next conversation, or stays (a draft not sent, the last one), said before the press.
  resolveTip?: string;
  // Spam beside Resolve; on a conversation in Spam, Not spam in its place.
  onSpam?: (spam: boolean) => Promise<unknown>;
  // A chat conversation's statuses that would tell could not be read: its quiet way is offered anyway.
  noticesFailed?: boolean;
  // An admin may open the channel's settings from the timeline's line for a channel closing it by itself.
  canManageChannels?: boolean;
  // Returns to the list; the button shows only where the thread replaces the list (a phone).
  onBack?: () => void;
  // The server runs Autofix: narrow screens get the fix's one line under the header.
  autofix?: boolean;
  // Above the messages: what moved out of or into the conversation. Per message: where it came from, and its menu.
  before?: ReactNode;
  messageLabel?: (item: Message) => ReactNode;
  messageMenu?: (item: Message) => ReactNode;
  messageNote?: (item: Message) => ReactNode;
  // The automatic drafts a person decided on (decidedAutomatic): what AI would have done with each, on the reply sent
  // from it or at the discard.
  shadowDrafts?: AIDraft[];
  // Inside the "AI sent · to check" list: the next conversation to check, after a check.
  checkNext?: { left: number; onNext: () => void; onBack?: () => void };
  // The person reading, whom a note may have asked.
  currentAgentId?: string;
}

// One press resolves the conversation without the details pane (a drawer on narrower screens); a resolved or
// closed one offers the way back. The press is answered at once (Resolving…) and a failure says so beside the button.
type SetStatus = (status: SettableStatus, options?: { notify?: boolean }) => Promise<unknown>;

function StatusButton({ conversation, onSetStatus, noticesFailed, resolveTip }: { conversation: Conversation; onSetStatus: SetStatus; noticesFailed: boolean; resolveTip?: string }) {
  const tipId = useId();
  // The status being set while busy: the conversation reads resolved before the list has reloaded.
  const [busy, setBusy] = useState<SettableStatus>();
  const [failed, setFailed] = useState(false);
  const done = conversation.status === 'resolved' || conversation.status === 'closed';
  const target = done ? 'open' : 'resolved';
  // The server says which statuses would tell the customer now; only then is there a quiet way to offer.
  // A chat conversation whose answer is still on its way cannot be pressed: the press might tell. If it never
  // comes, the quiet way is offered beside the plain words.
  const channel = conversation.channel_ref?.name ?? messages.theChannel;
  const notices = noticesOf(conversation);
  const known = notices !== undefined;
  const tells = known && notices.includes(target);
  const waiting = !known && mayTell(conversation) && !noticesFailed;
  const quietOffered = tells || (!known && mayTell(conversation) && noticesFailed);
  // Resolving an email conversation may ask its customer for a rating, its chat may tell them, or both.
  const asks = !done && ratingOf(conversation).includes(target);
  const chat = chatNoticesOf(conversation)?.includes(target) ?? false;
  const tellName = done ? messages.reopenAndTellName(channel) : asks ? messages.resolveAndAskName(chat ? channel : undefined) : messages.resolveAndTellName(channel);
  const change = (quiet: boolean) => {
    if (busy || waiting) return;
    setBusy(target);
    setFailed(false);
    (quiet ? onSetStatus(target, { notify: false }) : onSetStatus(target)).catch((error) => setFailed(!needsFields(error))).finally(() => setBusy(undefined));
  };
  // Resolve says what comes after it; where it already has a tip (it asks for a rating), that comes first.
  const next = !done && !busy ? resolveTip : undefined;
  const tip = [tells && !busy && asks ? tellName : undefined, next].filter(Boolean).join(' · ') || undefined;
  // aria-disabled, not disabled: a disabled button drops the keyboard focus, and Reopen takes its place.
  const words = busy ? (busy === 'resolved' ? messages.resolving : messages.reopening) : tells ? (done ? messages.reopenAndTell : messages.resolveAndTell) : done ? messages.reopen : messages.resolve;
  // Its name is set, never read from its content: the tip drawn after it on focus would join the name.
  const button = <button type="button" className="status-button" aria-disabled={Boolean(busy) || waiting || undefined} aria-busy={waiting || undefined} onClick={() => change(false)}
    aria-label={tells && !busy ? tellName : tip ? words : undefined} data-tip={tip} aria-describedby={next ? tipId : undefined}>
    {done ? <RotateCcwIcon /> : <CheckCircleIcon />}{words}</button>;
  return <>
    {quietOffered ? <span className="status-split">{button}
      <ActionMenu label={done ? messages.moreWaysToReopen : messages.moreWaysToResolve} icon={null} disabled={Boolean(busy)} onApply={() => change(true)}>
        {(apply) => <button type="button" onClick={() => apply(undefined)}>{done ? <>{messages.reopenQuietly}{' '}<small>{messages.reopenQuietlyUse}</small></>
          : asks ? <>{messages.resolveQuietly}{' '}<small>{messages.noRatingRequest(chat)}</small></> : messages.resolveQuietly}</button>}
      </ActionMenu></span> : button}
    {next && <span id={tipId} className="sr-only">{next}</span>}
    {failed && <p role="alert" className="error-copy status-button-error">{messages.statusChangeFailed}</p>}
  </>;
}

// Spam files the conversation and its sender's later mail in Spam; Not spam puts it back where it was.
function SpamButton({ spam, onSpam }: { spam: boolean; onSpam: (spam: boolean) => Promise<unknown> }) {
  const [busy, setBusy] = useState(false);
  const press = () => {
    if (busy) return;
    setBusy(true);
    onSpam(spam).finally(() => setBusy(false));
  };
  // On a phone Spam is an icon in the title row; Not spam takes Resolve's place.
  return <button type="button" className={spam ? 'status-button spam-button' : 'status-button'} aria-disabled={busy || undefined} data-tip={spam ? messages.spamTip : messages.notSpamTip} onClick={press}>
    {spam ? <BanIcon /> : <RotateCcwIcon />}<span className={spam ? 'spam-button-label' : undefined}>{spam ? messages.spam : messages.notSpam}</span></button>;
}

export function TimelinePanel({ conversation, rules, channelLabel, helpCenterLabel, items, afterFirstCustomerMessage, loading = false, loadFailed = false, onRetryLoad, onRetryTimeline, emptyText, timezone, onRetryDelivery, detailsOpen = false, suggestionWaiting = false, onToggleDetails, detailsToggleRef, agentNames, viewers = [], onSetStatus, resolveTip, onSpam, headerActions, noticesFailed = false, canManageChannels = false, onBack, autofix = false, before, messageLabel, messageMenu, messageNote, shadowDrafts, checkNext, currentAgentId }: TimelinePanelProps) {
  // A role that reads conversations but not their messages is told so instead of waiting for them.
  const readsMessages = useHolds()('messages:read');
  const firstCustomer = items.findIndex((item) => item.kind === 'incoming');
  const event = conversation ? <StatusEvent conversation={conversation} timezone={timezone} canManageChannels={canManageChannels} /> : null;
  // The line stands at its time, before a message of the same moment (the notice it caused).
  const at = conversation?.last_status_change?.at;
  const next = at ? items.findIndex((item) => Date.parse(item.created_at) >= Date.parse(at)) : -1;
  const eventAt = !at ? -1 : next === -1 ? items.length : next;
  const media = useMemo(() => galleryOf(items), [items]);
  const shadow = useMemo(() => shadowPlaces(items, shadowDrafts), [items, shadowDrafts]);
  const noteOf = (item: Message) => {
    const note = messageNote?.(item);
    const sent = shadow.sent.get(item.id);
    return sent ? <>{note}<AutoAnswerSlot render={(marks) => <marks.ShadowMark draft={sent} />} /></> : note;
  };
  const autoEvents = useMemo(() => autoAnswerPlaces(items), [items]);
  // The rules that ran: on arrival after the message that opened it, after a wait where it ran; a reader of rules opens the rule.
  const ruleRuns = rules?.arrival_rules ?? conversation?.arrival_rules;
  const waitRuns = rules?.time_rules ?? conversation?.time_rules;
  const ruleEvents = useMemo(() => ruleEventPlaces(items, ruleRuns, waitRuns), [items, ruleRuns, waitRuns]);
  const linkRules = useHolds()('channels:read');
  // A conversation asked for a rating loads its lines (and the header's rating) from their own chunk.
  const latest = conversation?.satisfaction ?? undefined;
  const asked = Boolean(latest) || items.some((item) => item.notice_kind === 'satisfaction_survey');
  const rating = satisfactionPart.use(asked);
  const ratings = rating.status === 'ready' ? rating.module : undefined;
  // Until they can be drawn, the messages wait under the skeleton: a line that arrives after them would move them.
  const holding = asked && rating.status === 'loading';
  const ratingEvents = useMemo(() => ratings?.satisfactionPlaces(items, latest), [ratings, items, latest]);
  const contact = conversation?.contact_name ?? messages.someone;
  const discards = (index: number) => <>{ruleEvents.get(index)?.map((run, at) => <RuleEventSlot key={`rule:${at}`} run={run} timezone={timezone} linkRules={linkRules} />)}
    {shadow.discards.get(index)?.map((draft) =>
    <AutoAnswerSlot key={draft.id} render={(marks) => <marks.ShadowDiscardEvent draft={draft} timezone={timezone} />} />)}
    {autoEvents.get(index)?.map((line) => <AutoAnswerSlot key={`${line.message.id}:${line.kind}`} render={(marks) => <marks.AutoAnswerEvent line={line} timezone={timezone} />} />)}
    {ratings && ratingEvents?.get(index)?.map((line) => <ratings.SatisfactionLine key={`${line.satisfaction.id}:${line.kind}`} line={line} contact={contact} timezone={timezone} />)}</>;
  const [opened, setOpened] = useState<string | null>(null);
  const openMedia = useCallback((attachmentId: string) => { mediaViewerPart.preload(); setOpened(attachmentId); }, []);
  const closeMedia = useCallback(() => setOpened(null), []);
  const aroundBefore = (index: number) => <>{index === eventAt && event}{discards(index)}</>;
  const aroundAfter = (index: number) => (index === firstCustomer ? afterFirstCustomerMessage : null);
  const card = (item: Message, index: number) => <Fragment key={item.id}>{aroundBefore(index)}<MessageItem item={item} timezone={timezone} currentAgentId={currentAgentId} onRetryDelivery={onRetryDelivery} channelName={conversation?.channel_ref?.name}
    approvedBy={item.author_agent_id ? agentNames?.get(item.author_agent_id) : undefined} label={messageLabel?.(item)} menu={messageMenu?.(item)} note={noteOf(item)} onOpenMedia={openMedia}
    after={item.ai_draft_outcome === 'auto_sent' && item.auto_answer ? <AutoAnswerSlot height="var(--control)" render={(marks) => <marks.AutoCheckLine message={item} timezone={timezone} next={checkNext} />} />
      : ratings && item.notice_kind === 'satisfaction_survey' ? <ratings.SurveyAfter message={item} latest={latest} timezone={timezone} /> : undefined} />
    {aroundAfter(index)}</Fragment>;
  // A help chat conversation lays out its chat lines as bubbles (#124), from the presence chunk; until it is there, as cards.
  const chatView = presenceViewPart.use(conversation?.channel === 'help_chat');
  const scroller = useRef<HTMLDivElement>(null);
  useNewestInView(scroller, conversation?.id, items, currentAgentId);
  const back = onBack && <button type="button" className="thread-back" onClick={onBack}><ChevronLeftIcon /><span className="thread-back-label">{messages.backToInbox}</span></button>;
  // Nothing open (I5-a): no title and no actions for a conversation that does not exist, only the way back on a
  // phone and one line in the middle of the pane.
  if (!conversation && items.length === 0 && !loading && !loadFailed) {
    return (
      <section className="timeline-panel" aria-label={messages.timeline}>
        {back && <header className="timeline-header">{back}</header>}
        {emptyText && <p className="timeline-empty">{emptyText}</p>}
      </section>
    );
  }
  return (
    <section className="timeline-panel" aria-label={messages.timeline}>
      <header className="timeline-header">
        {back}
        <div>
          {/* Focused on a phone once a resolve opened the next conversation (#269), so a screen reader starts at its title. */}
          {conversation && <h2 tabIndex={-1}>{conversation.subject}</h2>}
          {!conversation && loadFailed === 'not_found' && <h2>{messages.conversationNotFound}</h2>}
          {conversation && <div className="timeline-meta">{ownRef(conversation) && <span className="ref-copy"><span className="conv-ref">{ownRef(conversation)}</span>
            <CopyButton value={ownRef(conversation) ?? ''} className="icon-button" label={messages.copyReference(ownRef(conversation) ?? '')}><CopyIcon /></CopyButton></span>}
            {/* Status and priority are in the details; the line says what is pressing and who wrote (I1-a). */}
            <HeaderMark conversation={conversation} timezone={timezone} />
            {ratings ? <ratings.RatingMark conversation={conversation} timezone={timezone} />
              // The same words hold the mark's place while its chunk loads, so the header does not move.
              : latest?.state === 'rated' && latest.rating && <span className="rating-mark" data-rating={latest.rating} aria-hidden="true">
                {latest.rating === 'good' && <CheckIcon />}{messages.ratedMark(latest.rating)}</span>}
            {channelLabel && <span className="channel-pill">{channelLabel}</span>}
            {helpCenterLabel && <span className="channel-pill">{helpCenterLabel}</span>}
            {/* Anyone can type any address into the help chat: say so, and link the chat it came from. */}
            {conversation.channel === 'help_chat' && <Part part={presenceViewPart} render={(view) => <view.HelpChatLine conversationId={conversation.id} />} />}
            <a className="timeline-contact" href={`/contacts/${conversation.contact_id}`} aria-label={messages.openContact(conversation.contact_name)}>
              {conversation.contact_name}</a></div>}
          {conversation?.channel === 'help_chat' && <Part part={presenceViewPart} render={(view) => <view.LiveChatLine conversationId={conversation.id} timezone={timezone} />} />}
          {conversation && viewers.length > 0 && <Part part={presenceViewPart} render={(view) => <view.ConversationViewers viewers={viewers} timezone={timezone} />} />}
        </div>
        {conversation && (headerActions || onSetStatus || onSpam || onToggleDetails) && <div className="timeline-actions">
          {headerActions}
          {onSpam && conversation.status === 'spam' ? <SpamButton spam={false} onSpam={onSpam} />
            : <>
              {onSetStatus && <StatusButton key={conversation.id} conversation={conversation} onSetStatus={onSetStatus} noticesFailed={noticesFailed} resolveTip={resolveTip} />}
              {onSpam && <SpamButton spam onSpam={onSpam} />}
            </>}
          {onToggleDetails && <button type="button" className="details-toggle" ref={detailsToggleRef}
            aria-expanded={detailsOpen} aria-controls="conversation-details" onClick={onToggleDetails}
            aria-label={suggestionWaiting ? `${messages.showDetails}, ${messages.aiSuggestionWaiting}` : undefined}>
            <PanelRightIcon /><span className="details-toggle-label">{messages.showDetails}</span>{suggestionWaiting && <span className="details-badge" aria-hidden="true" />}</button>}
        </div>}
      </header>
      {autofix && conversation && onToggleDetails && <AutofixStrip conversationId={conversation.id} customerName={conversation.contact_name} timezone={timezone} onOpenDetails={onToggleDetails} />}
      <div className="timeline-scroll" ref={scroller}>
        <div className="timeline-stack">
          {!conversation && loadFailed === 'not_found' && <div className="empty-copy"><p>{messages.conversationNotFoundExplanation}</p>
            <a href="/" className="link-action page-back">{messages.backToInbox}</a></div>}
          {!conversation && loadFailed === true && <div role="alert" className="empty-copy"><p>{messages.conversationNotLoaded}</p>
            <button type="button" onClick={onRetryLoad}>{messages.retryLoad}</button></div>}
          {conversation && !readsMessages && <p className="empty-copy">{messages.messagesClosed}</p>}
          {((loading && items.length === 0) || holding) && <LoadingStatus key={conversation?.id} onRetry={onRetryTimeline} shape={<TimelineSkeleton />} />}
          {before}
          {!holding && <>
          {chatView.status === 'ready' && conversation ? <chatView.module.ChatTimeline items={items} conversationId={conversation.id} contactName={conversation.contact_name} timezone={timezone} card={card} before={aroundBefore} after={aroundAfter} menu={messageMenu} onRetryDelivery={onRetryDelivery} />
            : items.map(card)}
          {eventAt === items.length && event}
          {discards(items.length)}
          </>}
        </div>
      </div>
      {opened && <MediaGalleryAt items={items} media={media} attachmentId={opened} timezone={timezone} onClose={closeMedia} />}
    </section>
  );
}

// The last status change when something other than a person on the team made it: an AI agent, the customer,
// their Reopen command, the channel closing it by itself, an import. Only the last one is known.
function StatusEvent({ conversation, timezone, canManageChannels }: { conversation: Conversation; timezone: string; canManageChannels: boolean }) {
  const change = conversation.last_status_change;
  // A change auto-answer made has its own line at its time (auto-answer-marks), from the reply AI sent.
  // A status a rule set (on arrival or after a wait) is said by the rule's own line (rule-events.tsx).
  if (!change || change.by === 'agent' || change.by === 'auto_answer' || change.by === 'auto_answer_silent' || change.by === 'customer_feedback' || change.by === 'rule') return null;
  const channel = conversation.channel_ref;
  const words = change.by === 'token' ? messages.statusEvent.token(change.name || messages.statusEvent.aiAgent, change.to)
    : change.by === 'customer' ? (change.to === 'spam' ? messages.statusEvent.spamSender : messages.statusEvent.customer)
    : change.by === 'command' ? messages.statusEvent.command
    : change.by === 'import' ? messages.statusEvent.imported(messages.statuses[change.to])
    : <>{messages.statusEvent.autoClose}{channel && <> ({canManageChannels ? <a href={`/settings/channels/${channel.id}?tab=messages`}>{channel.name}</a> : channel.name} {messages.statusEvent.setting})</>}</>;
  const icon = change.by === 'auto_close' ? <ClockIcon /> : change.to === 'open' ? <RotateCcwIcon /> : change.to === 'resolved' ? <CheckCircleIcon /> : <CircleDotIcon />;
  return <p className="status-event">{icon}<span>{words}</span>
    <time dateTime={change.at} title={stampTitle(change.at, timezone)}>{formatDate(change.at, timezone)}{zoneSuffix(change.at, timezone)}</time></p>;
}

// shadowPlaces puts each decided automatic draft where it happened: on the reply sent from it, or before the first
// message at or after the person discarded it (at the end when none came after).
function shadowPlaces(items: Message[], drafts: AIDraft[] | undefined) {
  const sent = new Map<string, AIDraft>();
  const discards = new Map<number, AIDraft[]>();
  for (const draft of drafts ?? []) {
    if (draft.outcome === 'discarded' && draft.decided_at) {
      const at = Date.parse(draft.decided_at);
      const next = items.findIndex((item) => Date.parse(item.created_at) >= at);
      const index = next === -1 ? items.length : next;
      discards.set(index, [...(discards.get(index) ?? []), draft]);
    } else if (draft.sent_message_id) sent.set(draft.sent_message_id, draft);
  }
  return { sent, discards };
}

// autoAnswerPlaces puts the lines of each reply AI sent where they happened: the Pending it left, the customer's answer,
// and the quiet resolve 7 days later, each before the first message after it.
export type AutoAnswerLine = { kind: 'pending' | 'feedback' | 'silent'; at: string; message: Message };
function autoAnswerPlaces(items: Message[]) {
  const places = new Map<number, AutoAnswerLine[]>();
  for (const message of items) {
    const auto = message.ai_draft_outcome === 'auto_sent' ? message.auto_answer : undefined;
    if (!auto) continue;
    const lines: AutoAnswerLine[] = [{ kind: 'pending', at: message.created_at, message }];
    if (auto.feedback && auto.feedback_at) lines.push({ kind: 'feedback', at: auto.feedback_at, message });
    if (auto.resolution === 'silent' && auto.resolved_at) lines.push({ kind: 'silent', at: auto.resolved_at, message });
    for (const line of lines) {
      const next = items.findIndex((item) => Date.parse(item.created_at) > Date.parse(line.at));
      const index = next === -1 ? items.length : next;
      places.set(index, [...(places.get(index) ?? []), line]);
    }
  }
  return places;
}

type AutoAnswerMarks = typeof import('./auto-answer-marks');
// The line's height while its chunk loads, so the timeline does not move when it arrives.
const slotHeight = 'calc(var(--fs-label) * 1.34 + 8px)';

// AutoAnswerSlot draws an auto-answer line from its lazy part, holding its place while the part loads.
function AutoAnswerSlot({ render, height = slotHeight }: { render: (marks: AutoAnswerMarks) => ReactNode; height?: string }) {
  const state = autoAnswerPart.use();
  if (state.status === 'ready') return render(state.module);
  return state.status === 'error' ? null : <p aria-hidden="true" style={{ minHeight: height, margin: 0 }} />;
}

// The header says which clock and when in full words, since the details (with Targets) hide below 75 rem.
function HeaderMark({ conversation, timezone }: { conversation: Conversation; timezone: string }) {
  const mark = slaMark(slaOf(conversation), timezone, useMinuteNow());
  return mark ? <span className={`sla-mark sla-${mark.tone}`} aria-label={mark.full} data-tip={mark.full}><ClockIcon />{mark.header}</span> : null;
}

// The pictures, videos and voice clips of a conversation in timeline order, as the timeline shows them: not the
// stored raw email, and not an image embedded in a formatted email (it is part of that email, often a logo).
function galleryOf(items: Message[]): GalleryItem[] {
  return items.flatMap((item) => item.attachments
    .filter((file) => file.id !== item.email?.original_attachment_id && !file.inline)
    .flatMap((file) => {
      const kind = mediaKind(file.content_type);
      return kind ? [{ file, kind, sender: senderOf(item), at: item.created_at }] : [];
    }));
}

function senderOf(item: Message) {
  return item.author_name ?? item.email?.from ?? item.origin?.from ?? messages.someone;
}

// The gallery opens at the file pressed. An embedded image shown in the plain-text view is in no list: it opens alone.
function MediaGalleryAt({ items, media, attachmentId, timezone, onClose }: { items: Message[]; media: GalleryItem[]; attachmentId: string; timezone: string; onClose: () => void }) {
  let list = media;
  let start = media.findIndex((entry) => entry.file.id === attachmentId);
  if (start === -1) {
    const owner = items.find((item) => item.attachments.some((file) => file.id === attachmentId));
    const file = owner?.attachments.find((entry) => entry.id === attachmentId);
    const kind = file && mediaKind(file.content_type);
    if (!owner || !file || !kind) return null;
    list = [{ file, kind, sender: senderOf(owner), at: owner.created_at }];
    start = 0;
  }
  // Safari does not focus a button on a press: the gallery gives the focus back to the one that opened it by name.
  const opener = `[data-media-open="${attachmentId}"]`;
  return <Part part={mediaViewerPart} render={(viewer) => <viewer.MediaGallery items={list} start={start} timezone={timezone} onClose={onClose} opener={opener} />} />;
}
