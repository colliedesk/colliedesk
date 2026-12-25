import { QueryClientContext } from '@tanstack/react-query';
import { useContext, useEffect, useState } from 'react';
import type { BulkConversationChanges } from '../../../api/client';
import type { NamedField } from '../../../api/conversation-fields';
import { fieldMessages as m } from './field-messages';
import { raise } from './field-store';
import { Names, StopCard } from './stop-card';

interface Missing { conversation_id: string; fields: NamedField[] }
const missingOf = (error: unknown) => (error as { detail?: { missing?: Missing[] } }).detail?.missing ?? [];

// A bulk resolve or close is all or nothing: the card says which conversations are in the way and offers the rest.
export function BulkStop({ error, ids, changes, run, select, open }: {
  error: unknown; ids: string[]; changes: BulkConversationChanges; run: (ids: string[], changes: BulkConversationChanges) => Promise<unknown>;
  select: (ids: Set<string>) => void; open?: (id: string) => void;
}) {
  const [missing, setMissing] = useState<Missing[]>(() => missingOf(error));
  // 'refused' first; 'shown' once only the ones in the way are selected; 'done' once the others changed.
  const [state, setState] = useState<'refused' | 'shown' | 'done'>('refused');
  const [done, setDone] = useState(0);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  // Resolved or closed one by one since the refusal: not in the way any more, and not among the others.
  const [gone, setGone] = useState<readonly string[]>([]);
  const client = useContext(QueryClientContext);
  useEffect(() => client?.getMutationCache().subscribe((event) => {
    if (event.type !== 'updated' || event.action.type !== 'success') return;
    const { conversationId, changes: made } = (event.mutation.state.variables ?? {}) as { conversationId?: string; changes?: BulkConversationChanges };
    if (!conversationId || (made?.status !== 'resolved' && made?.status !== 'closed')) return;
    setMissing((now) => now.filter((item) => item.conversation_id !== conversationId));
    setGone((now) => [...now, conversationId]);
  }), [client]);
  const blocked = missing.map((item) => item.conversation_id);
  if (blocked.length === 0) return null;
  const verb = changes.status === 'closed' ? 'close' as const : 'resolve' as const;
  const names = [...new Set(missing.flatMap((item) => item.fields.map((field) => field.name)))];
  const still = ids.filter((id) => !gone.includes(id));
  const others = still.filter((id) => !blocked.includes(id));
  const showBlocked = () => {
    select(new Set(blocked));
    setState('shown');
    const row = document.querySelector<HTMLElement>(`[data-conversation-id="${blocked[0]}"] .conversation-row`);
    row?.focus();
    row?.scrollIntoView?.({ block: 'nearest' });
  };
  const openFirst = () => {
    const first = missing[0];
    raise({
      conversationId: first.conversation_id, missing: first.fields, details: true, verb,
      label: verb === 'close' ? m.close : m.resolve,
      run: (update) => update?.(first.conversation_id, { status: changes.status!, ...(changes.notify === false ? { notify: false } : {}) }),
    });
    open?.(first.conversation_id);
  };
  const rest = async () => {
    if (busy) return;
    setBusy(true);
    setFailed(false);
    try {
      await run(others, changes);
      setDone(others.length);
      select(new Set(blocked));
      setState('done');
    } catch (again) {
      // Something changed meanwhile: the card says the new list, or that the others did not change.
      const now = missingOf(again);
      if (now.length > 0) setMissing(now); else setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  const openButton = <button type="button" onClick={openFirst}>{m.openFirst}</button>;
  const listed = <Names names={names} joiner="or" />;
  const offers = state === 'refused' && others.length > 0;
  return <StopCard actions={offers ? <>
    <button type="button" aria-busy={busy || undefined} onClick={() => void rest()}>{m.others(verb, others.length)}</button>
    <button type="button" className="link-button" onClick={showBlocked}>{m.showThe(blocked.length)}</button></> : openButton}>
    {state === 'done' ? <>{m.doneCount(done, verb)}<b>{m.stillOpen(blocked.length)}</b>{m.andSelected(blocked.length)}{listed}.</>
      : state === 'shown' ? <>{m.theseNeed(blocked.length)}{listed}{m.openToFill(blocked.length)}</>
      : <><b>{m.nothingChanged}</b> {others.length > 0 ? <>{m.someNeed(blocked.length, still.length)}{listed}{m.beforeThem(verb)}</>
        : <>{m.allNeed(still.length)}{listed}{m.firstOpen(still.length)}</>}</>}
    {failed && <> {m.othersFailed}</>}
  </StopCard>;
}
