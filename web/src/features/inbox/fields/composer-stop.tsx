import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { QueryClient } from '@tanstack/react-query';
import { useEffect, useLayoutEffect, useState } from 'react';
import type { RefObject } from 'react';
import { createPortal } from 'react-dom';
import { fieldsApi, fieldsKey, valuesKey } from '../../../api/conversation-fields';
import type { FieldList, NamedField } from '../../../api/conversation-fields';
import type { Conversation } from '../../../api/schemas';
import { fieldMessages as m, nameList } from './field-messages';
import { flushSaves, isSaving, lift, markSending, raise, revealField, sendingFor, stopOf, useFieldStore } from './field-store';
import type { Stop } from './field-store';
import { Names, StopCard } from './stop-card';

interface Gate {
  conversationId: string;
  client: QueryClient;
  // Send and resolve was pressed.
  resolve: boolean;
  // The saved reply whose actions close the conversation, when one does.
  macro?: { title: string; drop: () => void };
  // Apply actions: nothing is sent.
  applyOnly: boolean;
  // Sends or applies after all, resolving or not.
  proceed: (resolve: boolean) => void;
  // False once the box is gone (another conversation was opened): then nothing is sent from it.
  alive: () => boolean;
}

// The conversation whose check is under way: a second press waits for it.
const checking = new WeakMap<QueryClient, string>();
// The replies that left, by conversation: a check overtaken by one has nothing left to hold.
const left = new Map<string, number>();

// A reply that leaves, by whatever button, ends the card that says it did not; one that fails was never sent.
function watchSends(client: QueryClient, conversationId: string) {
  return client.getMutationCache().subscribe((event) => {
    if (event.type !== 'updated' || (event.action.type !== 'success' && event.action.type !== 'error')) return;
    const sent = event.mutation.state.variables as { conversationId?: string; kind?: string; body?: string } | undefined;
    if (sent?.conversationId !== conversationId || sent.body === undefined) return;
    if (event.action.type === 'error') { if (sendingFor === conversationId) markSending(undefined); return; }
    if (sent.kind !== 'outgoing') return;
    left.set(conversationId, (left.get(conversationId) ?? 0) + 1);
    const kind = stopOf(conversationId)?.composer?.kind;
    if (kind && kind !== 'sent-open') lift(conversationId);
  });
}

// Before a reply that resolves leaves, the needed fields are read: an empty one holds it back and nothing is sent.
// Returns whether the press stops here (the check goes on from it).
export function holdForFields(gate: Gate): boolean {
  const { conversationId, client, resolve, macro, applyOnly, proceed, alive } = gate;
  if (!resolve && !macro) return false;
  if (checking.get(client) === conversationId) return true;
  const status = client.getQueryData<Conversation>(['conversations', 'one', conversationId])?.status;
  if (status === 'resolved' || status === 'closed') return false;
  const known = client.getQueryData<FieldList>(fieldsKey);
  const needs = (list?: FieldList) => list?.items.some((field) => !field.archived_at && field.required_on_close) ?? false;
  // A workspace with no needed field is held back only while a field is on its way. A refusal from the server is still said.
  const saving = isSaving(conversationId);
  if (known && !needs(known) && !saving) {
    if (resolve) markSending(conversationId);
    return false;
  }
  checking.set(client, conversationId);
  const before = left.get(conversationId);
  const wanted = () => alive() && left.get(conversationId) === before;
  const go = (andResolve: boolean) => {
    lift(conversationId);
    if (!wanted()) return;
    markSending(andResolve ? conversationId : undefined);
    proceed(andResolve);
  };
  const card = (missing: NamedField[], composer: NonNullable<Stop['composer']>) => {
    if (!wanted()) return;
    const verb = 'send' as const;
    const label = composer.kind === 'apply' ? m.applyActions : macro && !resolve ? m.sendReply : m.send;
    raise({
      conversationId, missing, details: false, verb, label, status, composer,
      run: () => { document.querySelector<HTMLElement>('.details-panel .drawer-close')?.click(); go(resolve); },
    });
  };
  const check = async () => {
    try {
      // Which fields are needed, when nothing read them yet. Without the answer the server decides the resolve.
      // Asked once, not through the cache: a list still being retried there would hold the reply for seconds.
      if (!known && !saving && !needs(await fieldsApi.list().catch(() => undefined))) {
        checking.delete(client);
        go(resolve);
        return;
      }
      const refused = await flushSaves(conversationId);
      if (refused === '') throw new Error('fields not saved');
      // A refused save sends nothing: the field says why.
      if (refused) {
        if (alive()) revealField(refused);
        return;
      }
      const values = await fieldsApi.values(conversationId);
      client.setQueryData(valuesKey(conversationId), values);
      if (values.missing_to_close.length === 0) { checking.delete(client); go(resolve); return; }
      card(values.missing_to_close, macro
        ? { kind: applyOnly ? 'apply' : 'macro', title: macro.title, drop: () => { lift(conversationId); macro.drop(); } }
        : { kind: 'send', without: () => go(false) });
    } catch {
      card([], { kind: 'unread', retry: () => { lift(conversationId); if (!holdForFields(gate)) go(resolve); }, ...(macro ? {} : { without: () => go(false) }) });
    } finally {
      checking.delete(client);
    }
  };
  void check();
  return true;
}

// The server refused a saved reply's actions for an empty needed field: nothing of them was applied.
export function raiseForApply(conversationId: string, error: unknown, title: string, sent: string | undefined, again: () => unknown) {
  const detail = (error as { detail?: { missing?: { fields: NamedField[] }[] } }).detail;
  raise({
    conversationId, missing: detail?.missing?.[0]?.fields ?? [], details: false, verb: 'send', label: m.applyActions,
    composer: { kind: sent ? 'sent-open' : 'apply', title, drop: () => lift(conversationId) },
    run: () => { lift(conversationId); return again(); },
  });
}

// The card above the reply box: what did not happen, which field is empty, and the way on.
export function ComposerStop({ conversationId, box }: { conversationId: string; box: RefObject<HTMLTextAreaElement | null> }) {
  useFieldStore();
  const client = useQueryClient();
  useEffect(() => watchSends(client, conversationId), [client, conversationId]);
  const stop = stopOf(conversationId);
  const composer = stop?.composer;
  const [host, setHost] = useState<HTMLElement>();
  // The card sits above the box, so it is drawn at the top of the composer.
  useLayoutEffect(() => {
    const parent = box.current?.closest('.composer');
    if (!parent) return undefined;
    const node = document.createElement('div');
    parent.prepend(node);
    setHost(node);
    return () => node.remove();
  }, [box]);
  // The fields filled meanwhile (by this person or anyone): the card has nothing left to say.
  const values = useQuery({ queryKey: valuesKey(conversationId), queryFn: () => fieldsApi.values(conversationId), enabled: Boolean(composer) });
  const filled = stop && stop.missing.length > 0 && values.data
    && stop.missing.every((field) => values.data.items.some((item) => item.field.id === field.id && item.value !== null));
  if (!stop || !composer || !host || (filled && composer.kind !== 'sent-open')) return null;
  const names = stop.missing.map((field) => field.name);
  const one = names.length === 1;
  const fill = () => raise({ ...stop, details: true });
  const fillButton = <button type="button" onClick={fill}>{one ? m.fillItIn : m.fillThemIn}</button>;
  const without = composer.without && <button type="button" className="link-button" onClick={composer.without}>{m.sendWithout}</button>;
  return createPortal(composer.kind === 'unread'
    ? <StopCard actions={<><button type="button" onClick={composer.retry}>{m.tryAgain}</button>{without}</>}><b>{m.notSentYet}</b> {m.couldNotCheck}</StopCard>
    : composer.kind === 'sent-open'
      ? <StopCard actions={fillButton}><b>{m.sentStillOpen}</b> <Names names={names} /> {m.justNeeded(one)}</StopCard>
      : composer.kind === 'send'
        ? <StopCard actions={<>{fillButton}{without}</>}><b>{m.notSentYet}</b> {m.toResolveFill(nameList(names))}</StopCard>
        : <StopCard actions={<>{fillButton}<button type="button" className="link-button" onClick={composer.drop}>{m.removeMacro(composer.title ?? '')}</button></>}>
          <b>{composer.kind === 'apply' ? m.nothingApplied : m.notSentYet}</b> {m.macroNeeds(composer.title ?? '', nameList(names))}</StopCard>, host);
}
