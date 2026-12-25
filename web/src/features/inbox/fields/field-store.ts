import type { QueryClient } from '@tanstack/react-query';
import { useSyncExternalStore } from 'react';
import type { UpdateConversationRequest } from '../../../api/client';
import type { NamedField } from '../../../api/conversation-fields';

// What the fields of the open conversation share with the reply box and the bulk bar: what is typed or on its way, and
// what a refused resolve is waiting for. Kept for the session, so text typed in a field is still there after a visit to
// another conversation.

export interface Edit {
  text: string;
  // The save refused or never answered; the text stays.
  failed?: boolean;
  // Resolves to whether the server took it.
  saving?: Promise<boolean>;
  // Left in a shape that is no value (letters in a number, half a date): never sent.
  bad?: boolean;
}

// The save of a field on its way, also once something else has been typed over it.
export interface Flight { text: string; done: Promise<boolean> }

export type Update = (conversationId: string, value: UpdateConversationRequest) => void | Promise<unknown>;

export interface Stop {
  conversationId: string;
  missing: NamedField[];
  // The details card: shown once it is true, with the button that runs the refused action again.
  details: boolean;
  verb: 'resolve' | 'close' | 'send';
  label: string;
  // Runs the refused action again; update changes the conversation that is open.
  run: (update?: Update) => unknown;
  // The conversation's status when it was raised: a later change ends the stop.
  status?: string;
  // The card above the reply box.
  composer?: { kind: 'send' | 'macro' | 'apply' | 'sent-open' | 'unread'; title?: string; without?: () => void; drop?: () => void; retry?: () => void };
}

const edits = new Map<string, Edit>();
const stops = new Map<string, Stop>();
const listeners = new Set<() => void>();
let version = 0;
const changed = () => { version++; for (const listener of listeners) listener(); };
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener); }; };

export const useFieldStore = () => useSyncExternalStore(subscribe, () => version);

const at = (conversationId: string, fieldId: string) => `${conversationId}:${fieldId}`;
export const editOf = (conversationId: string, fieldId: string) => edits.get(at(conversationId, fieldId));
export function setEdit(conversationId: string, fieldId: string, edit?: Edit) {
  if (edit) edits.set(at(conversationId, fieldId), edit);
  else edits.delete(at(conversationId, fieldId));
  changed();
}

const flights = new Map<string, Flight>();
export const flightOf = (conversationId: string, fieldId: string) => flights.get(at(conversationId, fieldId));
export function setFlight(conversationId: string, fieldId: string, flight: Flight) {
  const key = at(conversationId, fieldId);
  flights.set(key, flight);
  void flight.done.then(() => { if (flights.get(key) === flight) flights.delete(key); });
}
const savesOf = (conversationId: string) => [...flights].filter(([key]) => key.startsWith(`${conversationId}:`));

// Blurs the control being typed in and waits for every save of this conversation: undefined once all were taken, else
// the field whose save was refused, or '' when one is still on its way after 10 seconds.
export async function flushSaves(conversationId: string): Promise<string | undefined> {
  const active = document.activeElement;
  if (active instanceof HTMLElement && active.closest('.cf-list')) active.blur();
  savers.get(conversationId)?.();
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<string>((resolve) => { timer = setTimeout(() => resolve(''), 10_000); });
  const all = Promise.all(savesOf(conversationId).map(async ([key, flight]) => (await flight.done ? undefined : key.slice(conversationId.length + 1))))
    .then((refused) => refused.find((fieldId) => fieldId !== undefined));
  try { return await Promise.race([all, late]); } finally { clearTimeout(timer); }
}

// A status change waits for the field saves under way, then goes once; a refused save stops it. It hooks in before the
// request leaves (the mutation cache's onMutate), so the first bundle carries none of it.
const holding = new WeakSet<object>();
const waiting = new Set<string>();
// Silent wherever a refusal for empty fields is silent; held names the field to show.
const held = (fieldId: string) => Object.assign(new Error('held for a field'), { detail: { missing: true, held: fieldId } });
export function holdStatusForSaves(client: QueryClient) {
  const cache = client.getMutationCache();
  if (holding.has(cache)) return;
  holding.add(cache);
  const before = cache.config.onMutate;
  cache.config.onMutate = async (...args) => {
    await before?.(...args);
    const { conversationId, changes } = (args[0] ?? {}) as { conversationId?: string; changes?: UpdateConversationRequest };
    if (!conversationId || !changes?.status || savesOf(conversationId).length === 0) return;
    // A second press while the first one waits sends nothing.
    if (waiting.has(conversationId)) throw held('');
    waiting.add(conversationId);
    let refused: string | undefined;
    try { refused = await flushSaves(conversationId); } finally { waiting.delete(conversationId); }
    if (refused !== undefined) throw refused ? held(refused) : new Error('fields not saved');
  };
}
export const isSaving = (conversationId: string) => savesOf(conversationId).length > 0;

// Opens the details where they are a drawer.
export function openDetails() {
  const shell = document.querySelector('.inbox-shell');
  if (shell && shell.getAttribute('data-details-open') !== 'true' && !window.matchMedia?.('(min-width: 80rem)').matches) document.querySelector<HTMLElement>('.details-toggle')?.click();
}
// Brings a field, and the words under it, into view and focus.
export function revealField(fieldId: string) {
  openDetails();
  requestAnimationFrame(() => {
    const control = document.querySelector<HTMLElement>(`.cf-list [id$="${fieldId}"]`);
    control?.scrollIntoView?.({ block: 'nearest' });
    control?.focus({ preventScroll: true });
  });
}

// The block of a conversation saves what is typed and not saved yet before a flush waits for it.
const savers = new Map<string, () => void>();
export function setSaver(conversationId: string, save: () => void) {
  savers.set(conversationId, save);
  return () => { if (savers.get(conversationId) === save) savers.delete(conversationId); };
}

// The conversation whose reply is on its way with Send and resolve: a refusal of that resolve is said above the box.
export let sendingFor: string | undefined;
export const markSending = (conversationId: string | undefined) => { sendingFor = conversationId; };

export const stopOf = (conversationId: string) => stops.get(conversationId);
export function raise(stop: Stop) {
  stops.set(stop.conversationId, stop);
  changed();
}
export function lift(conversationId: string) {
  if (stops.delete(conversationId)) changed();
}
// Opening a conversation ends the stops of the others.
export function liftOthers(conversationId: string) {
  let gone = false;
  for (const id of stops.keys()) if (id !== conversationId) gone = stops.delete(id) || gone;
  if (gone) changed();
}

// The header's Resolve or the details' Status menu: which was pressed last, to repeat the refused action the same way.
export let lastPress: 'header' | 'details' | undefined;
export const notePress = (from: 'header' | 'details' | undefined) => { lastPress = from; };
