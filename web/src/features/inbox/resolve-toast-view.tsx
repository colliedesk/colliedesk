import { useEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import { messages } from '../../messages';
import { XIcon } from '../../ui/icons';
import { composing, isTyping } from '../../lib/typing-target';
import type { Conversation, SettableStatus } from '../../api/schemas';
import { formatListTime } from '../../lib/format-date';
import type { Resolved, ResolveContext, Shape, ToastState } from './resolve-toast';
import { resolveToastMessages as text } from './resolve-toast-messages';
import { chatNoticesOf } from './status-tell';
import { fromLeft } from './use-list-keys';

// nextAfter is the conversation to open once `from` is resolved: the row under it in the list as it is now (after),
// else the nearest one over it, never `from` itself and never one skip names (a teammate writes a reply there). Where
// it left the list, its rows of before say where it was, as j does: the last row of a page with more pages opens the
// row that moved up from the next page. A conversation that was never in the list starts at the first row.
export function nextAfter(before: string[], after: string[], from: string, skip: (id: string) => boolean): string | undefined {
  const still = after.indexOf(from);
  const was = before.indexOf(from);
  const start = still !== -1 ? still + 1
    : was !== -1 ? fromLeft(after, { above: before[was - 1], below: before[was + 1] }, 1) ?? 0
    : 0;
  const ok = (id: string) => id !== from && !skip(id);
  return after.slice(start).find(ok) ?? after.slice(0, still === -1 ? start : still).reverse().find(ok);
}

const nextOf = (ctx: ResolveContext, before: string[], from: string) => {
  const flow = ctx.latest.current.flow;
  return flow ? nextAfter(before, flow.rows(), from, flow.skip) : undefined;
};
// Opens `to` in place of `from`; the hook keeps its toast for that change of conversation.
const open = (ctx: ResolveContext, from: string, to: string) => {
  ctx.opening.current = to;
  ctx.latest.current.flow?.onAdvance?.(from, to);
};
const toldBy = (conversation: Conversation, loud: boolean) =>
  (loud && (chatNoticesOf(conversation)?.includes('resolved') ?? false)) ? conversation.channel_ref?.name ?? messages.theChannel : undefined;
// The answer says whether a rating request was scheduled: Send and resolve may make the conversation qualify only now.
const ratingOf = (ctx: ResolveContext, conversation: Conversation, result: unknown, loud: boolean) => {
  const rating = (result as Partial<Conversation> | undefined)?.satisfaction;
  return loud && rating?.state === 'scheduled' ? { contact: conversation.contact_name, at: formatListTime(rating.due_at, ctx.timezone) } : undefined;
};
const baseOf = (ctx: ResolveContext, conversation: Conversation, options: { notify?: boolean } | undefined, result: unknown) => {
  const loud = options?.notify !== false;
  return { id: conversation.id, subject: conversation.subject, from: (conversation.status === 'pending' ? 'pending' : 'open') as SettableStatus,
    told: toldBy(conversation, loud), rating: ratingOf(ctx, conversation, result, loud) };
};

// prefetchNext asks for the messages of the conversation a resolve will open, while the status changes.
export function prefetchNext(ctx: ResolveContext, before: string[], from: string) {
  const guess = nextOf(ctx, before, from);
  if (guess) ctx.latest.current.flow?.onPrefetch?.(guess);
}

// settle runs once the header or Send and resolve changed the status (#269). Send and resolve, and Resolve with nothing
// unsent in the box, open the next conversation of the list; a draft not sent stays and the toast offers Next
// conversation; the last one stays and says so.
export function settle(ctx: ResolveContext, conversation: Conversation, status: SettableStatus, options: { notify?: boolean } | undefined, before: string[], draft: boolean, result: unknown) {
  ctx.setFailed(false);
  ctx.setHeld(false);
  if (status !== 'resolved') { ctx.setResolved(undefined); return; }
  const base = baseOf(ctx, conversation, options, result);
  // The list was read again with the change: the next one is found in it, from where this one was at the press.
  const now = ctx.latest.current.flow;
  const to = now?.onAdvance ? nextOf(ctx, before, conversation.id) : undefined;
  if (!now?.onAdvance) ctx.setResolved({ ...base, shape: 'plain' });
  else if (!to) ctx.setResolved({ ...base, shape: 'last', draft, before });
  else if (draft) ctx.setResolved({ ...base, shape: 'draft', draft, before });
  else { open(ctx, conversation.id, to); ctx.setResolved({ ...base, shape: 'advanced' }); }
}

// fromDetails: the details' Status menu resolved it, a deliberate edit: it stays, and the toast offers the next one.
export function fromDetails(ctx: ResolveContext, conversation: Conversation, options: { notify?: boolean } | undefined, result: unknown, before: string[]) {
  const now = ctx.latest.current.flow;
  const shape: Shape = !now?.onAdvance ? 'plain' : nextOf(ctx, before, conversation.id) ? 'details' : 'last';
  ctx.setFailed(false);
  ctx.setHeld(false);
  ctx.setResolved({ ...baseOf(ctx, conversation, options, result), shape, before });
}

// Next conversation (or J) from a toast that stayed: the toast then reads as an advance, its Undo still there.
export function goNext(ctx: ResolveContext, shown: Resolved) {
  const flow = ctx.latest.current.flow;
  if (!flow?.onAdvance) return;
  const to = nextOf(ctx, shown.before ?? flow.rows(), shown.id);
  if (!to) { ctx.setResolved((current) => (current === shown ? { ...shown, shape: 'last' } : current)); return; }
  open(ctx, ctx.latest.current.selectedId ?? shown.id, to);
  ctx.setHeld(false);
  // The draft stays on the conversation left behind: the toast no longer says it is here.
  ctx.setResolved((current) => (current === shown ? { ...shown, shape: 'advanced', draft: false } : current));
}

// reopened: Undo put the status back; the resolved conversation opens again when the toast had moved on.
export function reopened(ctx: ResolveContext, shown: Resolved) {
  const here = ctx.latest.current.selectedId;
  if (here && here !== shown.id && ctx.latest.current.flow?.onAdvance) open(ctx, here, shown.id);
}

// The two lines of the toast (spec #269 §1.3): what was resolved (its subject once the next conversation opened), then
// the last one, a kept draft, the chat that told, the rating request.
function lines({ shown, failed }: ToastState): [string, string] {
  if (failed) return [messages.statusChangeFailed, ''];
  if (shown.undone) return [messages.ratingCancelled(messages.statuses[shown.from]), ''];
  const first = shown.shape === 'advanced' ? text.resolvedSubject(shown.subject) : text.resolvedTitle;
  return [first, [shown.shape === 'last' ? text.lastOneInList : '', shown.draft ? text.draftKept : '', text.resolvedMore(shown.told, shown.rating)].filter(Boolean).join(' ')];
}

// What the inbox's live regions say: the toast's lines (polite), or an Undo that failed (assertive).
export function said(state: ToastState): string {
  return state.failed ? '' : lines(state).filter(Boolean).join(' ');
}
export function alerted(state: ToastState): string {
  return state.failed ? messages.statusChangeFailed : '';
}

// ResolveToast draws the toast. Z presses Undo and J Next conversation, outside a text field and a dialog (as J and K of
// the list); J runs before the list's own J (capture), only while the toast offers Next conversation.
export function ResolveToast({ state }: { state: ToastState }) {
  const { shown, failed, busy, lineId, onBack } = state;
  const [first, second] = lines(state);
  const offersNext = !failed && !shown.undone && (shown.shape === 'draft' || shown.shape === 'details');
  const backOffered = !failed && !shown.undone && shown.shape === 'last' && onBack;
  const latest = useRef({ state, offersNext });
  latest.current = { state, offersNext };
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const key = event.key.toLowerCase();
      if ((key !== 'z' && key !== 'j') || event.defaultPrevented || composing(event) || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey || isTyping(event.target)) return;
      if (event.target instanceof Element && event.target.closest('[role="dialog"], [role="alertdialog"], [role="menu"], details[open]')) return;
      const now = latest.current;
      if (now.state.shown.undone) return;
      if (key === 'z') { event.preventDefault(); now.state.onUndo(); return; }
      if (now.offersNext) { event.preventDefault(); now.state.onNext(); }
    };
    document.addEventListener('keydown', onKey, true);
    return () => document.removeEventListener('keydown', onKey, true);
  }, []);
  return <ToastFrame lineId={lineId} first={first} second={second} onHold={state.onHold} onDismiss={state.onDismiss}>
    {backOffered && <button type="button" className="link-action" onClick={onBack}>{messages.backToInbox}</button>}
    {offersNext && <button type="button" className="link-action" aria-keyshortcuts="J" onClick={state.onNext}>{text.nextConversation}<kbd aria-hidden="true">J</kbd></button>}
    {!shown.undone && <UndoButton busy={busy} onUndo={state.onUndo} />}
  </ToastFrame>;
}

// Undo with its Z keycap, as every toast of the inbox offers it.
export const UndoButton = ({ busy, onUndo }: { busy?: boolean; onUndo: () => void }) =>
  <button type="button" className="link-action" aria-keyshortcuts="Z" disabled={busy} onClick={onUndo}>{messages.undo}<kbd aria-hidden="true">Z</kbd></button>;

// ToastFrame is the toast of the inbox: two lines (what happened, then what else), its buttons and Dismiss. The resolve
// toast and the toast of a saved reply's actions (#117) both draw it.
// keepBox: a press on the toast leaves the reply box as it is (open, its focus kept), so on a phone the box does not fold
// under the finger and move the toast before the click lands.
export function ToastFrame({ lineId, first, second, onHold, onDismiss, keepBox = false, children }: { lineId: string; first: string; second: string;
  onHold?: (held: boolean) => void; onDismiss: () => void; keepBox?: boolean; children?: ReactNode }) {
  return <div role="group" aria-labelledby={lineId} className="resolve-toast"
    onPointerDown={keepBox ? (event) => event.stopPropagation() : undefined} onMouseDown={keepBox ? (event) => event.preventDefault() : undefined}
    onMouseEnter={() => onHold?.(true)} onMouseLeave={() => onHold?.(false)} onFocus={() => onHold?.(true)} onBlur={() => onHold?.(false)}>
    <p className="toast-text"><span className="toast-subject" id={lineId}>{first}</span>{second && <>{' '}<span className="toast-more">{second}</span></>}</p>
    <span className="toast-actions">
      {children}
      <button type="button" className="icon-button" aria-label={messages.dismiss} onClick={onDismiss}><XIcon /></button>
    </span></div>;
}
