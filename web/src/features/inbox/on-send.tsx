import { useContext, useEffect, useId, useRef, useState } from 'react';
import type { MutableRefObject, RefObject } from 'react';
import { createPortal } from 'react-dom';
import { z } from 'zod';
import { QueryClientContext } from '@tanstack/react-query';
import { api, ConflictError, InvalidRequestError, request } from '../../api/client';
import type { Conversation, Generated, SavedReply } from '../../api/schemas';
import { useCreateAction } from '../../api/use-create';
import { formatListTime } from '../../lib/format-date';
import { hasActions, onSendMessages, onSendText, useInactive, ZapIcon } from '../../lib/on-send';
import type { SavedReplyActions } from '../../lib/on-send';
import { useHolds } from '../../lib/permissions-context';
import { usePhone } from '../../lib/use-phone';
import { composing, isTyping } from '../../lib/typing-target';
import { messages } from '../../messages';
import { XIcon } from '../../ui/icons';
import { ToastFrame, UndoButton } from './resolve-toast-view';
import { chatNoticesOf } from './status-tell';
import './on-send.css';
import { ComposerStop, holdForFields, raiseForApply } from './fields/composer-stop';
import { needsFields } from './fields/needs-fields';

// The actions of a saved reply in the reply box (#117, spec §4): picked with the reply, shown as a chip "On send: …",
// applied once the reply is sent (or alone with Apply actions), said in a toast with Undo. This module loads with the
// reply pickers' chunk; the composer, in the first bundle, only keeps the picked reply and asks this code to run it.

// What the box keeps of a picked reply with actions (in its draft too). denied: the role cannot change the conversation,
// so the text went in without them and the box says why.
export interface PickedMacro { id: string; title: string; actions: SavedReplyActions; denied?: boolean }

// What the composer asks of this code: pick (a saved reply was inserted) and run (apply the macro, after the reply
// was sent when sent names it). run resolves once applied or refused, never rejects.
// stop is asked before a send: true when the macro cannot run there (a status on a conversation in Spam), and nothing goes.
export interface OnSendHandle { pick?: (reply: SavedReply) => void; run?: (sent?: unknown) => Promise<void>; stop?: (resolve?: boolean, again?: { current?: (resolve: boolean, checked: boolean) => void }) => boolean }

type Application = Generated<'SavedReplyApplication'>;
type Note = Generated<'SavedReplyPartNote'>;
const applicationSchema = z.custom<Application>((value) => typeof value === 'object' && value !== null && 'id' in value);

export const onSendWords = {
  apply: 'Apply actions',
  applyShort: 'Apply',
  denied: 'Text only: your role can’t apply its actions.',
  noReplies: 'Text only: your role can’t send the reply they follow.',
  spam: 'This conversation is in Spam: its status can’t be set. Mark it Not spam, then send.',
  inserted: (title: string) => `Inserted ${title}. Its actions run when you send.`,
  replaced: (next: string, old: string) => `Actions of ${next} replace those of ${old}.`,
  removed: (title: string) => `Actions of ${title} removed. The text stays.`,
  chip: (title: string, summary: string) => `Actions of ${title}, on send: ${summary}`,
  chipWaiting: (title: string, summary: string) => `Actions of ${title}, when the reply is sent: ${summary}`,
  remove: (title: string) => `Remove the actions of ${title}`,
  applied: (title: string) => `Applied ${title}`,
  undid: (title: string) => `Undid ${title}`,
  notApplied: 'Actions not applied',
  replySent: 'The reply was sent. ',
  notAppliedMore: (sent: boolean, title: string, reason: string) => `${sent ? 'The reply was sent. ' : ''}${title}: ${reason}. Apply again, or set them by hand.`,
  noAnswer: 'the server did not answer',
  applyAgain: 'Apply again',
  undoFailed: 'Undo failed. Nothing changed.',
  undoFailedMore: 'Check your connection, then press Undo again.',
  staysSent: 'The reply stays sent.',
  kept: (parts: string) => `Kept: ${parts}.`,
  changedSince: (part: string) => `${part} (changed since)`,
  deletedSince: (part: string) => `${part} (deleted since)`,
  nothing: 'Nothing changed.',
  skipped: (reasons: string) => `Skipped: ${reasons}.`,
  told: (channel: string) => `Told the customer on ${channel}.`,
  rating: (at: string) => `Rating request at ${at}.`,
  setTo: (status: string) => `Set to ${status}`,
  priority: (priority: string) => `${priority} priority`,
  toYou: 'Assigned to you',
  to: (name: string) => `Assigned to ${name}`,
  unassigned: 'Unassigned',
  added: (tags: string) => `Added ${tags}`,
  removedTags: (tags: string) => `Removed ${tags}`,
  deactivated: (name: string) => `${name} is deactivated`,
  someTagDeleted: 'a tag that was deleted',
  already: (status: string) => `status was already ${status}`,
  keptPart: { status: 'status', priority: 'priority', assignee: 'assignee', add_tag: 'tag', remove_tag: 'tag' } as Record<Note['part'], string>,
};
const w = onSendWords;
const statusName = (status: string) => messages.statuses[status as keyof typeof messages.statuses] ?? status;
// Past three tags a toast counts the rest, as the chip does: twenty long names would cover the thread.
const names = (tags: { name: string }[]) => tags.slice(0, 3).map((tag) => tag.name).join(', ') + (tags.length > 3 ? onSendMessages.more(tags.length - 3) : '');

// doneText says, in the past, what applying changed (spec §4 T1).
export function doneText(applied: Application['applied'], agentId?: string): string {
  const parts: string[] = [];
  const to = applied.status?.to;
  if (to) parts.push(to === 'resolved' || to === 'closed' ? statusName(to) : w.setTo(statusName(to)));
  if (applied.priority?.to) parts.push(w.priority(messages.priorities[applied.priority.to as keyof typeof messages.priorities] ?? applied.priority.to));
  if (applied.assignee) {
    const who = applied.assignee.to;
    parts.push(!who ? w.unassigned : who.agent_id === agentId ? w.toYou : w.to(who.name ?? onSendMessages.removedTeammate));
  }
  if (applied.added_tags.length > 0) parts.push(w.added(names(applied.added_tags)));
  if (applied.removed_tags.length > 0) parts.push(w.removedTags(names(applied.removed_tags)));
  return parts.join(' · ');
}

// skippedText names what was not applied and why; a part already as the macro sets it is said only for the status.
export function skippedText(skipped: Note[]): string {
  const reasons = skipped.flatMap((note) => note.reason === 'agent_unavailable' ? [w.deactivated(note.name)]
    : note.reason === 'tag_deleted' ? [w.someTagDeleted]
    : note.reason === 'already_set' && note.part === 'status' ? [w.already(statusName(note.name))] : []);
  return reasons.length > 0 ? w.skipped(reasons.join('; ')) : '';
}

// What an undo kept: a part someone changed since, or a tag deleted since (by its name, kept from the apply; the server
// writes "a deleted tag" when it has none).
const keptText = (kept: Note[]) => kept.map((note) => {
  if (note.reason === 'tag_deleted') return note.name === 'a deleted tag' ? w.someTagDeleted : w.deletedSince(`tag ${note.name}`);
  const part = `${w.keptPart[note.part]} ${note.part === 'status' ? statusName(note.name) : note.name}`;
  return note.reason === 'changed_since' ? w.changedSince(part) : part;
}).join(', ');

// The reason a refusal gives, or that the server did not answer.
const reasonOf = (error: unknown) => (error instanceof TypeError || !(error instanceof Error) || !error.message || /^API \d+$/.test(error.message)
  ? w.noAnswer : error.message.replace(/\s*\([^()]*\/api\/[^()]*\)/g, '').replace(/\.$/, ''));

type Toast =
  | { kind: 'applied'; app: Application; more: string }
  | { kind: 'undone'; app: Application }
  | { kind: 'failed'; macro: PickedMacro; sent?: string; reason: string; retry: boolean }
  | { kind: 'undoFailed'; app: Application; reason: string };

interface OnSendProps {
  // chip: the chip and the toast, in the row of the box's buttons; hint: the line that says a role cannot apply them.
  part: 'chip' | 'hint';
  handle: MutableRefObject<OnSendHandle>;
  macro?: PickedMacro;
  setMacro: (macro?: PickedMacro) => void;
  kind: 'outgoing' | 'note';
  conversation: string;
  agentId?: string;
  timezone?: string;
  box: RefObject<HTMLTextAreaElement | null>;
}

// The toast goes where the resolve toast goes: at the foot of the list, or above the box on a phone.
const slotOf = (phone: boolean) => document.querySelector<HTMLElement>(phone ? '.toast-slot' : '.list-toasts');

export function OnSend(props: OnSendProps) {
  return props.part === 'hint' ? (props.macro?.denied ? <DeniedHint /> : null) : <OnSendChip {...props} />;
}

function DeniedHint() {
  const holds = useHolds();
  return <p role="status" className="composer-hint on-send-denied">{holds('conversations:update') ? w.noReplies : w.denied}</p>;
}

function OnSendChip({ handle, macro, setMacro, kind, conversation, agentId, timezone = 'UTC', box }: OnSendProps) {
  const holds = useHolds();
  // The inbox's lists and thread read the change again; a box shown alone (a test) has no cache to tell.
  const client = useContext(QueryClientContext);
  const phone = usePhone();
  const lineId = useId();
  const [said, setSaid] = useState('');
  const [alerted, setAlerted] = useState('');
  const [toast, setToast] = useState<Toast>();
  const [busy, setBusy] = useState(false);
  const latest = useRef(macro);
  latest.current = macro;
  // The open conversation as the inbox last read it (its status, the statuses its chat tells).
  const cached = () => client?.getQueryData<Conversation>(['conversations', 'one', conversation]);
  const settle = () => Promise.all([client?.invalidateQueries({ queryKey: ['conversations'] }), client?.invalidateQueries({ queryKey: ['messages', conversation] })]);
  // Applying (and undoing) is one request per press under its key: Apply again after a lost answer goes under the
  // same key, so the server applies it once.
  const applyCall = useCreateAction(({ reply, sent }: { reply: string; sent?: string }, key: string) =>
    request(`/api/v1/conversations/${conversation}/saved-replies/${reply}/apply`, applicationSchema,
      { method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify(sent ? { message_id: sent } : {}) }));
  const undoCall = useCreateAction((id: string, key: string) =>
    request(`/api/v1/saved-reply-applications/${id}/undo`, applicationSchema, { method: 'POST', headers: { 'Idempotency-Key': key } }));
  const apply = async (picked: PickedMacro, sent: string | undefined) => {
    setBusy(true);
    try {
      // Which statuses tell the customer is read before: once changed, the conversation lists the ones it would tell next.
      const before = cached();
      const app = await applyCall.run({ reply: picked.id, ...(sent ? { sent } : {}) });
      void settle();
      const done = doneText(app.applied, agentId);
      let told = '';
      let rating = '';
      // A status change may tell the customer in their chat or ask them for a rating, as a resolve does: the toast says so.
      if (app.applied.status) {
        const now = await api.conversation(conversation).catch(() => undefined);
        const notices = before ? chatNoticesOf(before) : undefined;
        if (notices?.includes(app.applied.status.to as never)) told = before?.channel_ref?.name ?? messages.theChannel;
        if (now?.satisfaction?.state === 'scheduled') rating = now.satisfaction.due_at;
      }
      const more = [done && `${done}.`, skippedText(app.skipped), told && w.told(told), rating && w.rating(formatListTime(rating, timezone))].filter(Boolean).join(' ');
      const shown: Toast = { kind: 'applied', app, more: more || w.nothing };
      setToast(shown);
      setAlerted('');
      setSaid(`${w.applied(app.saved_reply.title)}. ${shown.more}`);
    } catch (error) {
      // A needed field still empty: nothing was applied, and the card says which.
      if (needsFields(error)) { raiseForApply(conversation, error, picked.title, sent, () => apply(picked, sent)); return; }
      // A conversation in Spam keeps its status: the web says it in its own words (the server's ends in "Nothing was
      // changed", wrong after a reply that went) and trying again cannot apply. Any other conflict (a request under
      // the same key still running) may be tried again.
      const spam = error instanceof ConflictError && error.detail?.code === 'conversation_spam';
      const reason = spam ? w.spam.replace(/\.$/, '').replace(/, then send$/, '') : reasonOf(error);
      setToast({ kind: 'failed', macro: picked, sent, reason, retry: !spam });
      setAlerted(`${w.notApplied}. ${w.notAppliedMore(Boolean(sent), picked.title, reason)}`);
    } finally {
      setBusy(false);
    }
  };
  const undo = async (app: Application) => {
    if (busy) return;
    setBusy(true);
    try {
      const back = await undoCall.run(app.id);
      void settle();
      setToast({ kind: 'undone', app: back });
      setAlerted('');
      setSaid([w.undid(back.saved_reply.title), undoneMore(back)].filter(Boolean).join('. '));
    } catch (error) {
      // A refusal says why (a missing permission names it); a lost answer asks to try again.
      const reason = error instanceof InvalidRequestError && error.message ? error.message : w.undoFailedMore;
      setToast({ kind: 'undoFailed', app, reason });
      setAlerted(`${w.undoFailed} ${reason}`);
    } finally {
      setBusy(false);
    }
  };
  handle.current.pick = (reply) => {
    if (!hasActions(reply.actions)) return;
    const old = latest.current;
    // A role that cannot change the conversation, or cannot send the reply the actions follow, inserts the text only.
    if (!holds('conversations:update') || !holds('messages:send')) { setMacro({ id: reply.id, title: reply.title, actions: reply.actions, denied: true }); return; }
    setMacro({ id: reply.id, title: reply.title, actions: reply.actions });
    setSaid(old && !old.denied && old.id !== reply.id ? w.replaced(reply.title, old.title) : w.inserted(reply.title));
  };
  // Pressed Send with a macro that sets a status on a conversation in Spam: nothing goes, and the toast says why, as the
  // apply route refuses it before sending a reply.
  // A needed field still empty (#443) also holds back a reply that resolves, with or without a saved reply.
  handle.current.stop = (resolve = false, again) => {
    const picked = latest.current && !latest.current.denied ? latest.current : undefined;
    const sets = picked?.actions.status;
    if (picked && sets && cached()?.status === 'spam') {
      setToast({ kind: 'failed', macro: picked, reason: w.spam.replace(/\.$/, ''), retry: false });
      setAlerted(`${w.notApplied}. ${w.spam}`);
      return true;
    }
    if (!client || !again) return false;
    const closes = picked && (sets === 'resolved' || sets === 'closed');
    return holdForFields({
      conversationId: conversation, client, resolve, applyOnly: !box.current?.value.trim(), proceed: (andResolve) => again.current?.(andResolve, true), alive: () => Boolean(box.current?.isConnected),
      macro: closes ? { title: picked.title, drop: () => { setMacro(undefined); setSaid(w.removed(picked.title)); box.current?.focus(); } } : undefined,
    });
  };
  handle.current.run = async (sent) => {
    const picked = latest.current;
    if (!picked || picked.denied) return;
    setMacro(undefined);
    const id = (sent as { id?: unknown } | undefined)?.id;
    await apply(picked, typeof id === 'string' ? id : undefined);
  };
  // Z is Undo while the toast offers it, outside a text field and a dialog, as the resolve toast's.
  const offersUndo = toast?.kind === 'applied' || toast?.kind === 'undoFailed' ? toast.app : undefined;
  const latestUndo = useRef<() => void>(undefined);
  latestUndo.current = offersUndo ? () => void undo(offersUndo) : undefined;
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() !== 'z' || !latestUndo.current || event.defaultPrevented || composing(event) || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey || isTyping(event.target)) return;
      if (event.target instanceof Element && event.target.closest('[role="dialog"], [role="alertdialog"], [role="menu"], details[open]')) return;
      event.preventDefault();
      latestUndo.current();
    };
    document.addEventListener('keydown', onKey, true);
    return () => document.removeEventListener('keydown', onKey, true);
  }, []);
  const dismiss = () => { setToast(undefined); setSaid(''); setAlerted(''); };
  const slot = toast ? slotOf(phone) : null;
  const toastView = toast && (toast.kind === 'applied'
    ? <ToastFrame keepBox lineId={lineId} first={w.applied(toast.app.saved_reply.title)} second={toast.more} onDismiss={dismiss}><UndoButton busy={busy} onUndo={() => void undo(toast.app)} /></ToastFrame>
    : toast.kind === 'undone' ? <ToastFrame keepBox lineId={lineId} first={w.undid(toast.app.saved_reply.title)} second={undoneMore(toast.app)} onDismiss={dismiss} />
    : toast.kind === 'undoFailed' ? <ToastFrame keepBox lineId={lineId} first={w.undoFailed} second={toast.reason} onDismiss={dismiss}><UndoButton busy={busy} onUndo={() => void undo(toast.app)} /></ToastFrame>
    : <ToastFrame keepBox lineId={lineId} first={w.notApplied} second={toast.retry ? w.notAppliedMore(Boolean(toast.sent), toast.macro.title, toast.reason)
      : `${toast.sent ? w.replySent : ''}${toast.macro.title}: ${toast.reason}.`} onDismiss={dismiss}>
      {toast.retry && <button type="button" className="link-action" disabled={busy} onClick={() => void apply(toast.macro, toast.sent)}>{w.applyAgain}</button>}</ToastFrame>);
  const inactive = useInactive();
  const summary = macro && !macro.denied ? onSendText(macro.actions, { most: 3, inactive }) : '';
  const waiting = kind === 'note';
  return <>
    {summary && macro && <span className="on-send" role="group" data-waiting={waiting || undefined} data-tip={macro.title}
      aria-label={(waiting ? w.chipWaiting : w.chip)(macro.title, onSendText(macro.actions, { inactive }))}>
      <ZapIcon /><span className="on-send-label" aria-hidden="true">{waiting ? onSendMessages.onReply : onSendMessages.onSend}</span>
      <span className="on-send-what" aria-hidden="true">{summary}</span>
      <button type="button" className="icon-button" aria-label={w.remove(macro.title)}
        onClick={() => { setMacro(undefined); setSaid(w.removed(macro.title)); box.current?.focus(); }}><XIcon /></button></span>}
    {toastView && (slot ? createPortal(toastView, slot) : toastView)}
    {client && <ComposerStop conversationId={conversation} box={box} />}
    {createPortal(<><p aria-live="polite" className="sr-only">{said}</p><p aria-live="assertive" className="sr-only">{alerted}</p></>, document.body)}
  </>;
}

// What an undo says after its title: what it kept because someone changed it since, and that a sent reply stays sent.
function undoneMore(app: Application): string {
  return [app.kept.length > 0 ? w.kept(keptText(app.kept)) : '', app.message_id ? w.staysSent : ''].filter(Boolean).join(' ');
}
