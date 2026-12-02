import { useEffect, useId, useRef, useState } from 'react';
import type { Dispatch, RefObject, SetStateAction } from 'react';
import type { Conversation, SettableStatus } from '../../api/schemas';
import { lazyPart } from '../../ui/lazy-part';
import { satisfactionPart } from './satisfaction-part';

export type SetStatus = (conversationId: string, status: SettableStatus, options?: { notify?: boolean }) => Promise<unknown>;
// Where a resolve came from: Send and resolve always opens the next conversation; the header's Resolve does unless the
// box holds a draft not sent; the details' Status menu never does (a deliberate edit of the conversation's details).
export type ResolveOrigin = 'send' | 'header' | 'details';
// How the toast reads (spec #269 §1.3): advanced to the next conversation, stayed for a draft or for the details,
// nothing left in the list, or no list to go on in (Mentions).
export type Shape = 'advanced' | 'draft' | 'details' | 'last' | 'plain';
export interface Resolved { id: string; subject: string; from: SettableStatus; shape: Shape; draft?: boolean; told?: string; rating?: { contact: string; at: string }; undone?: boolean;
  // The list's rows when it was resolved: Next conversation starts from its place there, the list read since may lack it.
  before?: string[] }

// What the toast shows and what its buttons (and Z, J) do; drawn by resolve-toast-view.
export interface ToastState {
  shown: Resolved; failed: boolean; busy: boolean; lineId: string; onBack?: () => void;
  onNext: () => void; onUndo: () => void; onHold: (held: boolean) => void; onDismiss: () => void;
}

// What the chunk's code needs of the hook: its state, the latest of what it was given, and the inbox's status change.
export interface ResolveContext {
  onSetStatus?: SetStatus; timezone: string;
  latest: RefObject<{ resolved?: Resolved; busy: boolean; flow?: ResolveFlow; selectedId?: string }>;
  opening: RefObject<string | undefined>;
  setResolved: Dispatch<SetStateAction<Resolved | undefined>>;
  setFailed: (failed: boolean) => void; setHeld: (held: boolean) => void; setBusy: (busy: boolean) => void;
}

type ToastCode = typeof import('./resolve-toast-view');
// The chunk once it is there: a press then asks for the next conversation's messages in the same tick as the status.
let loaded: ToastCode | undefined;
const flowCode = (): Promise<ToastCode> => import('./resolve-toast-view').then((code) => (loaded = code));
export const resolveToastPart = lazyPart(flowCode);

// Long enough to read the line and press Undo (or Next conversation); held while the pointer or the focus is on it.
const toastMs = 8000;
// After Undo of a resolve that asked for a rating, the toast says the request is cancelled, briefly.
const undoneMs = 4000;

export interface ResolveFlow {
  // A row the next conversation passes over: a teammate is writing a reply there.
  skip: (id: string) => boolean;
  // The list's rows now (after a resolve, the list was read again).
  rows: () => string[];
  // Opens `to` in place of `from`, without a new history entry; undefined where there is no list to go on in.
  onAdvance?: (from: string, to: string) => void;
  // Asked for at the press, so the next conversation's messages are there when it opens.
  onPrefetch?: (id: string) => void;
  // The box of the open conversation holds a draft not sent (text, a file, an edited Cc).
  unsent: boolean;
  // On a phone the last one's toast offers the way back to the list.
  onBack?: () => void;
  // The status of a conversation in the list, to end the toast once a later change (a reply, a teammate) undid it.
  statusOf: (id: string) => Conversation['status'] | undefined;
}

/** Resolving (from the header, with Send and resolve, or from the details) says so in a toast with Undo. Send and
 * resolve, and the header's Resolve with nothing unsent in the box, open the next conversation of the list (#269):
 * the toast goes with them and names what was resolved; Undo puts it back where it was, quietly, and opens it again.
 * A resolve that stays (a draft not sent, the details) offers Next conversation (J); the last one says so. A chat that
 * already told the customer cannot take that message back, so the toast names it. Opening another conversation by
 * hand clears it. Z is Undo, J is Next conversation, outside a text field. */
export function useResolveToast(selected: Conversation | undefined, onSetStatus: SetStatus | undefined, timezone = 'UTC', flow?: ResolveFlow): {
  setStatus?: (status: SettableStatus, options?: { notify?: boolean }, origin?: ResolveOrigin) => Promise<unknown>;
  resolvedFromDetails: (conversation: Conversation, options: { notify?: boolean } | undefined, result: unknown, before: string[]) => void;
  // Send and resolve was pressed: the list is read now, before the reply moves the conversation in it.
  resolvePressed: () => void;
  view?: ToastState;
} {
  const [resolved, setResolved] = useState<Resolved>();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const [held, setHeld] = useState(false);
  const lineId = useId();
  // The conversation this toast itself opened (the next one, or the resolved one again on Undo): that is not a person
  // picking another conversation, so the toast stays.
  const opening = useRef<string | undefined>(undefined);
  const selectedId = selected?.id;
  useEffect(() => {
    if (selectedId !== undefined && selectedId === opening.current) { opening.current = undefined; return; }
    setResolved(undefined); setFailed(false); setHeld(false);
  }, [selectedId]);
  // Once it reads resolved, a later status (a customer's reply, a teammate, the details pane) ends the toast:
  // Undo would otherwise override that change.
  const status = resolved ? (selected?.id === resolved.id ? selected.status : flow?.statusOf(resolved.id)) : undefined;
  const [seen, setSeen] = useState(false);
  useEffect(() => {
    if (!resolved) { setSeen(false); return; }
    if (status === 'resolved') setSeen(true);
    // The status Undo sets back (while it runs, and after) is the toast's own: it stays to say the rating request is cancelled.
    else if (status !== undefined && seen && !resolved.undone && !busy) { setResolved(undefined); setHeld(false); }
  }, [resolved, status, seen, busy]);
  useEffect(() => {
    // An error stays until it is read and acted on.
    if (!resolved || held || failed) return;
    const timer = setTimeout(() => setResolved(undefined), resolved.undone ? undoneMs : toastMs);
    return () => clearTimeout(timer);
  }, [resolved, held, failed]);
  const latest = useRef({ resolved, busy, flow, selectedId });
  latest.current = { resolved, busy, flow, selectedId };
  // What a resolve does next, and the toast that says so, come with their own chunk (resolve-toast-view), asked for as
  // soon as a conversation is open: the first bundle carries none of it.
  useEffect(() => { if (selectedId) resolveToastPart.preload(); }, [selectedId]);
  const ctx: ResolveContext = { onSetStatus, timezone, latest, opening, setResolved, setFailed, setHeld, setBusy };
  // The status changes at the press, never after a chunk: the chunk only decides what shows once it has.
  // What a resolve needs before it is answered: the rating lines it may add, and the next conversation's messages.
  const ahead = (before: string[], from: string, draft: boolean) => {
    // A resolve may ask the customer for a rating: its lines load with the change, so the thread never waits for them.
    satisfactionPart.preload();
    if (!latest.current.flow?.onAdvance || draft) return;
    const prefetch = (part: ToastCode) => part.prefetchNext(ctx, before, from);
    if (loaded) prefetch(loaded); else void flowCode().then(prefetch, () => undefined);
  };
  const pressed = useRef<string[] | undefined>(undefined);
  const resolvePressed = () => {
    const rows = latest.current.flow?.rows() ?? [];
    pressed.current = rows;
    if (selectedId) ahead(rows, selectedId, false);
  };
  const setStatus = selected && onSetStatus ? async (status: SettableStatus, options?: { notify?: boolean }, origin: ResolveOrigin = 'header') => {
    const conversation = selected;
    const now = latest.current.flow;
    const sent = origin === 'send' ? pressed.current : undefined;
    pressed.current = undefined;
    const before = sent ?? now?.rows() ?? [];
    const draft = origin !== 'send' && Boolean(now?.unsent);
    const code = flowCode();
    if (status === 'resolved' && !sent) ahead(before, conversation.id, draft);
    const result = await onSetStatus(conversation.id, status, options);
    // Without its chunk (the network dropped) the status still changed; only the toast and the next conversation stay away.
    await code.then((part) => part.settle(ctx, conversation, status, options, before, draft, result), () => undefined);
    return result;
  } : undefined;
  const undo = (shown: Resolved) => {
    if (latest.current.busy || !onSetStatus) return;
    setBusy(true);
    setFailed(false);
    // A slow Undo never clears the toast of a conversation resolved after it.
    const clear = () => setResolved((now) => (now === shown ? undefined : now));
    // Undo cancels a rating request that has not gone yet: the toast says so for a moment instead of closing.
    const undone = () => (shown.rating ? setResolved((now) => (now === shown ? { ...shown, undone: true } : now)) : clear());
    onSetStatus(shown.id, shown.from, { notify: false }).then(async () => {
      await flowCode().then((part) => part.reopened(ctx, shown), () => undefined);
      undone(); setHeld(false);
    }, () => setFailed(true)).finally(() => setBusy(false));
  };
  const resolvedFromDetails = (conversation: Conversation, options: { notify?: boolean } | undefined, result: unknown, before: string[]) =>
    void flowCode().then((code) => code.fromDetails(ctx, conversation, options, result, before), () => undefined);
  const view: ToastState | undefined = resolved && {
    shown: resolved, failed, busy, lineId, onBack: flow?.onBack,
    onNext: () => void flowCode().then((code) => code.goNext(ctx, resolved)), onUndo: () => undo(resolved), onHold: setHeld,
    onDismiss: () => { setResolved(undefined); setHeld(false); setFailed(false); },
  };
  return { setStatus, resolvedFromDetails, resolvePressed, view };
}
