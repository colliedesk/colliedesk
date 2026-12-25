import { useState } from 'react';
import type { ReactNode } from 'react';
import type { Attachment, Message, MessageOrigin } from '../../api/schemas';
import { formatBytes } from '../../lib/format-bytes';
import { formatDate, stampTitle, zoneSuffix } from '../../lib/format-date';
import { messages } from '../../messages';
import { Avatar } from '../../ui/avatar';
import { LockIcon, SparklesIcon } from '../../ui/icons';
import { Part } from '../../ui/lazy-part';
import { AttachmentList } from './attachment-list';
import { presenceViewPart } from './presence-part';
import { EmailFrame } from './email-frame';
import { PlainTextBody } from './plain-text-body';
import { MarkdownBody } from './markdown-body';
import { boldMentions, NoteMentionsLine } from './note-mentions';

interface MessageItemProps {
  item: Message;
  timezone: string;
  onRetryDelivery?: (messageId: string) => void;
  // approvedBy names the person who sent a reply an AI agent drafted (the message's author).
  approvedBy?: string;
  // label says more about where the message came from (why a chat message is here); menu acts on it.
  label?: ReactNode;
  menu?: ReactNode;
  // note is a line about the message under its header, the width of the message (why AI added it).
  note?: ReactNode;
  // after is a line at the foot of the message, the width of the message (the check of a reply AI sent by itself).
  after?: ReactNode;
  // channelName is the conversation's channel, the author of a notice it sent by itself (named even once removed).
  channelName?: string;
  // onOpenMedia opens the conversation's gallery at a picture, video or voice clip of this message.
  onOpenMedia?: (attachmentId: string) => void;
  // The person reading: a note that asks them says who asked.
  currentAgentId?: string;
}

// The byline of a reply AI sent by itself (#281): words only, so the first bundle carries no more than these.
const sentByAI = { author: 'Sent by AI', cites: 'cites ', articles: (n: number) => `${n} articles` };
const shortTitle = (title: string) => (title.length > 28 ? `${title.slice(0, 27)}…` : title);

export function MessageItem(props: MessageItemProps) {
  return props.item.origin?.kind === 'automated_response' ? <AutomatedResponse {...props} /> : <FullMessage {...props} />;
}

// An automatic reply the source flagged (a messenger or bot acknowledgement) is an event: one line with a
// chevron, and the message behind it on demand.
function AutomatedResponse(props: MessageItemProps) {
  const [open, setOpen] = useState(false);
  const { item } = props;
  const from = item.origin?.from ?? item.author_name ?? messages.someone;
  return (
    <div className="message-event" data-message-id={item.id}>
      <button type="button" className="message-event-row" aria-expanded={open} title={open ? messages.collapseAutomatedResponse : messages.expandAutomatedResponse}
        onClick={() => setOpen(!open)}>
        <span className="message-event-chevron" aria-hidden="true">›</span>
        <span>{messages.automatedResponse(from)}</span>
        <time dateTime={item.created_at} title={stampTitle(item.created_at, props.timezone)}>{formatDate(item.created_at, props.timezone)}{zoneSuffix(item.created_at, props.timezone)}</time>
      </button>
      {open && <FullMessage {...props} />}
    </div>
  );
}

function FullMessage({ item, timezone, onRetryDelivery, approvedBy, label, menu, note, after, channelName, onOpenMedia, currentAgentId }: MessageItemProps) {
  const [plainText, setPlainText] = useState(false);
  const showHTML = Boolean(item.body_html) && !plainText;
  // The stored raw email is offered on its own, not mixed with the customer's files.
  const originalID = item.email?.original_attachment_id ?? null;
  const stored = item.attachments.filter((file) => file.id !== originalID);
  // The server marks a file inline only when its bytes are embedded in the HTML. While the HTML is shown such
  // an image is already on screen, so its row would repeat it; the file stays stored and downloadable, and
  // the row returns in the plain-text view, where nothing else shows the image.
  const files = showHTML ? stored.filter((file) => !file.inline) : stored;
  // Only mail (and mail imported from another helpdesk) is hard-wrapped by its client; every break of a chat or
  // a form, the batches of chat messages put together included, is one the customer typed.
  const typedBreaks = !item.email && !item.origin;
  const sender = approvedBy ?? item.author_name ?? messages.someone;
  // A token or draft line already names the person; the plain name would repeat it.
  const plainAuthor = item.author_name && !item.agent_token && !item.agent_request_id;
  const noticeAuthor = item.notice_kind ? channelName : undefined;
  // A reply AI sent by itself names AI as its author and the articles it cited (the check line under it says more).
  const bySelf = item.ai_draft_outcome === 'auto_sent';
  const cited = item.auto_answer?.articles ?? [];
  return (
    // The anchor a Mentions row or a mention email opens the conversation at.
    <article className={`message message-${item.kind}`} id={`message-${item.id}`} tabIndex={item.notice_kind === 'satisfaction_survey' ? -1 : undefined}>
      <header className="message-meta">
        <Avatar name={bySelf ? 'AI' : item.author_name ?? item.email?.from ?? (item.notice_kind ? noticeAuthor || messages.channelNoticeAuthor : kindLabel(item))} />
        <div className="message-byline">
          {bySelf && <span className="message-author">{sentByAI.author}</span>}
          {plainAuthor && !bySelf && <span className="message-author">{item.author_name}</span>}
          {noticeAuthor && <span className="message-author">{noticeAuthor}</span>}
          {!item.agent_token && item.agent_request_id && <span className="message-author">{messages.draftRewritten(sender)}</span>}
          {item.agent_token && <span className="message-author">{item.agent_request_id
            ? messages.draftApproved(item.agent_token.label, sender)
            : messages.writtenByAgentToken(item.agent_token.agent_name, item.agent_token.label)}</span>}
          <span className="message-kind">{item.kind === 'note' && <LockIcon />}{kindLabel(item)}</span>
          {/* A draft an agent token wrote is named by that token; only a draft the built-in AI wrote carries the AI mark. */}
          {item.ai_draft_id && item.ai_draft_source === 'written' && item.drafted_by
            && <span className="message-kind">{messages.draftedByToken(item.drafted_by.label, item.drafted_by.agent_name, item.ai_draft_outcome === 'auto_sent' ? null : item.ai_draft_outcome)}</span>}
          {bySelf && cited.length > 0 && <span className="message-kind message-auto">{sentByAI.cites}{cited.length === 1
            ? <a href={`/knowledge/articles/${cited[0].id}`} title={cited[0].title}>{shortTitle(cited[0].title)}</a>
            : <span title={cited.map((article) => article.title).join(', ')}>{sentByAI.articles(cited.length)}</span>}</span>}
          {item.ai_draft_id && item.ai_draft_source !== 'written' && !bySelf && <span className="message-kind message-ai"><span className="ai-chip" aria-hidden="true"><SparklesIcon />AI</span>
            {item.ai_draft_outcome === 'sent_edited' ? messages.fromAIDraftEdited : item.ai_draft_outcome === 'sent_unchanged' ? messages.fromAIDraftUnchanged : messages.fromAIDraft}</span>}
          {label}
        </div>
        <time dateTime={item.created_at} title={stampTitle(item.created_at, timezone)}>{formatDate(item.created_at, timezone)}{zoneSuffix(item.created_at, timezone)}</time>
        {menu}
      </header>
      {note}
      {item.email && <EmailEnvelope email={item.email} storedFiles={stored.length} timezone={timezone} />}
      {item.origin && <OriginLine origin={item.origin} />}
      {showHTML && item.body_html
        ? <EmailFrame title={messages.originalMessage} html={item.body_html} />
        : <div className="markdown-body">{item.kind === 'incoming' ? <PlainTextBody text={item.body} keepBreaks={typedBreaks} /> : <MarkdownBody text={item.kind === 'note' ? boldMentions(item.body, item.mentions) : item.body} />}</div>}
      {item.kind === 'note' && item.mentions && <NoteMentionsLine mentions={item.mentions} writer={item.author_name} currentAgentId={currentAgentId} timezone={timezone} />}
      {files.length > 0 && <AttachmentList items={files} onOpenMedia={onOpenMedia} />}
      {item.kind === 'outgoing' && item.cc.length > 0 && <div className="message-envelope"><span>{messages.ccLine(item.cc)}</span></div>}
      <DeliveryStatus item={item} onRetry={onRetryDelivery} />
      {item.body_html && (
        <div className="message-original">
          <button type="button" className="link-button" onClick={() => setPlainText(!plainText)}>
            {plainText ? messages.showFormattedEmail : messages.showPlainText}</button>
        </div>
      )}
      {after}
    </article>
  );
}

// A notice the channel sent by itself (its received notice) is no reply of the team, and says so.
function kindLabel({ kind, notice_kind }: Pick<Message, 'kind' | 'notice_kind'>) {
  if (notice_kind) return notice_kind === 'satisfaction_survey' ? messages.ratingRequest : messages.channelNotice;
  if (kind === 'note') return messages.noteMode;
  return kind === 'incoming' ? messages.incoming : messages.replyMode;
}

function EmailEnvelope({ email, storedFiles, timezone }: { email: NonNullable<Message['email']>; storedFiles: number; timezone: string }) {
  // Anyone can type any address into a web form or under a help center article, so that label replaces the generic one;
  // a help center request the visitor confirmed from its email proved the address (pass), marked from the presence chunk.
  const kind = email.via === 'web_form' || email.via === 'help_center' && email.authentication !== 'pass' ? email.via : email.authentication;
  const warning = kind === 'web_form' ? messages.webFormSender
    : kind === 'help_center' ? messages.helpCenterSender
    : kind === 'fail' ? messages.senderFailedVerification
    : kind === 'none' ? messages.senderNotVerified : undefined;
  const help = kind === 'pass' ? undefined : messages.senderHelp[kind];
  return (
    <div className="message-envelope">
      <span>{email.from}</span>
      {email.cc && email.cc.length > 0 && <span>{messages.ccLine(email.cc)}</span>}
      {email.via === 'help_center' && kind === 'pass' && <Part part={presenceViewPart} render={(view) => <view.ConfirmedSender email={email} timezone={timezone} />} />}
      {warning && <span className={`badge badge-${email.authentication}`} title={help}>{warning}<span className="sr-only"> {help}</span></span>}
      {email.attachments.length > 0 && storedFiles === 0 && <span>{messages.attachmentsNotImported(email.attachments.map((item) => item.filename))}</span>}
      {email.original_attachment_id && <a href={`/api/v1/attachments/${email.original_attachment_id}`} download="original-message.eml.gz">{messages.downloadOriginalEmail}</a>}
    </div>
  );
}

function DeliveryStatus({ item, onRetry }: { item: Message; onRetry?: (messageId: string) => void }) {
  if (!item.delivery) return null;
  // A help chat reply says whether it went into the chat or by email, from the presence chunk (#124); so does one a
  // sandbox sent to nobody (#116).
  if (item.delivery.via || item.delivery.simulated) return <Part part={presenceViewPart} render={(view) => <view.ChatDeliveryStatus item={item} onRetry={onRetry} />} />;
  const { status, last_error: lastError, reason_code: code } = item.delivery;
  // A reply saved while its channel was off, or before one was connected, waits to be retried; one with no channel or no address
  // to go to cannot be retried at all. Neither is a failed delivery.
  const off = status === 'failed' && (code === 'channel_off' || code === 'channel_not_connected');
  const never = status === 'failed' && (code === 'channel_removed' || code === 'no_recipient');
  return (
    <div className="message-envelope">
      <span className={`badge badge-delivery-${off || never ? 'queued' : status}`} title={lastError ?? undefined}>{off ? messages.deliverySavedNotSent : never ? messages.deliveryNotSent : messages.deliveryStatuses[status]}</span>
      {status === 'failed' && !never && item.delivery.retryable !== false && <button type="button" className="link-action" onClick={() => onRetry?.(item.id)}>{messages.retryDelivery}</button>}
      {/* A reply waiting because the server's mailbox credentials were refused, or its provider is switched off,
          says so: it may wait long. */}
      {(status === 'sent' || status === 'failed' || code === 'mailbox_server_config' || code === 'mailbox_switched_off' || code === 'mailbox_not_configured') && lastError && <span className="delivery-reason">{lastError}</span>}
    </div>
  );
}

function OriginLine({ origin }: { origin: MessageOrigin }) {
  const system = messages.systemNames[origin.system] ?? origin.system;
  const lists = (['to', 'cc', 'bcc'] as const).filter((field) => origin[field].length > 0);
  return (
    <div className="message-origin">
      <span>{`${messages.originKinds[origin.kind]} ${system}`}</span>
      {lists.map((field) => <span key={field}>{`${messages.recipients[field]}: ${origin[field].join(', ')}`}</span>)}
    </div>
  );
}

