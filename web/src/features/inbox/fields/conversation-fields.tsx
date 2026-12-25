import { QueryClientContext, skipToken, useQuery, useQueryClient } from '@tanstack/react-query';
import { useContext, useEffect, useId, useRef, useState } from 'react';
import type { UpdateConversationRequest } from '../../../api/client';
import { fieldsApi, fieldsKey, valuesKey } from '../../../api/conversation-fields';
import type { FieldValue, NamedField } from '../../../api/conversation-fields';
import type { Conversation } from '../../../api/schemas';
import { useHolds } from '../../../lib/permissions-context';
import { XIcon } from '../../../ui/icons';
import { noticesOf } from '../status-tell';
import { fieldMessages as m, dayText, numberOf } from './field-messages';
import { editOf, flightOf, flushSaves, holdStatusForSaves, lastPress, lift, liftOthers, markSending, notePress, openDetails, raise, revealField, sendingFor, setEdit, setFlight, setSaver, stopOf, useFieldStore } from './field-store';
import type { Stop } from './field-store';
import { commitEdit, FieldRow, stacked } from './field-row';
import { needsFields } from './needs-fields';
import { Names, StopCard } from './stop-card';
import './conversation-fields.css';

export { BulkStop } from './bulk-stop';

interface BlockProps {
  conversationId: string;
  status?: Conversation['status'];
  onUpdate?: (conversationId: string, value: UpdateConversationRequest) => void | Promise<unknown>;
}

// Beyond this many fields the empty ones that nothing waits for are folded away.
const folded = 8;
// Once a block was drawn, the next one holds its labels and place while its values are read.
let drawnOnce = false;
let lastHeight = 0;
// Show or hide of the empty fields is kept for the session.
let showAll = false;

export function ConversationFields({ conversation, onUpdate }: { conversation: Pick<Conversation, 'id' | 'status'>; onUpdate?: BlockProps['onUpdate'] }) {
  // Details drawn without the app's query cache have nothing to read the fields with.
  return useContext(QueryClientContext) ? <Block key={conversation.id} conversationId={conversation.id} status={conversation.status} onUpdate={onUpdate} /> : null;
}

const missingOf = (error: unknown, conversationId: string): NamedField[] => {
  const detail = (error as { detail?: { missing?: { conversation_id: string; fields: NamedField[] }[] } }).detail;
  return detail?.missing?.find((item) => item.conversation_id === conversationId)?.fields ?? detail?.missing?.[0]?.fields ?? [];
};

function Block({ conversationId, status, onUpdate }: BlockProps) {
  const holds = useHolds();
  const canEdit = holds('conversations:update') && Boolean(onUpdate);
  const client = useQueryClient();
  useFieldStore();
  const definitions = useQuery({ queryKey: fieldsKey, queryFn: fieldsApi.list, staleTime: 30_000 });
  const values = useQuery({ queryKey: valuesKey(conversationId), queryFn: () => fieldsApi.values(conversationId) });
  const prefix = useId();
  const controlOf = (fieldId: string) => `${prefix}${fieldId}`;
  const heading = useRef<HTMLHeadingElement>(null);
  const section = useRef<HTMLElement>(null);
  const card = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(showAll);
  const [clearing, setClearing] = useState<string>();
  const [busy, setBusy] = useState(false);
  // A field written here does not fold away while this conversation stays open.
  const [touched] = useState(() => new Set<string>());
  const latest = useRef({ onUpdate, status });
  latest.current = { onUpdate, status };
  const items = values.data?.items ?? [];

  const save = (fieldId: string, text: string) => {
    touched.add(fieldId);
    const send = () => latest.current.onUpdate?.(conversationId, { fields: [{ id: fieldId, value: text === '' ? null : text }] });
    // Two saves of one field never go side by side: the later one waits, or the earlier could land last.
    const before = flightOf(conversationId, fieldId)?.done;
    let result: Promise<unknown>;
    if (before) result = before.then(send);
    else try { result = Promise.resolve(send()); } catch (error) { result = Promise.reject(error); }
    const saving: Promise<boolean> = result.then(async () => {
      await client.invalidateQueries({ queryKey: valuesKey(conversationId) });
      if (editOf(conversationId, fieldId)?.saving === saving) setEdit(conversationId, fieldId);
      return true;
    }, () => {
      if (editOf(conversationId, fieldId)?.saving === saving) setEdit(conversationId, fieldId, { text, failed: true });
      return false;
    });
    setFlight(conversationId, fieldId, { text, done: saving });
    setEdit(conversationId, fieldId, { text, saving });
  };
  const saveRef = useRef(save);
  saveRef.current = save;
  const itemsRef = useRef(items);
  itemsRef.current = items;

  // What is typed and not yet sent is sent before a resolve waits for the saves, and when the block goes without the
  // field being left (the browser's Back).
  useEffect(() => {
    const saveAll = () => { for (const item of itemsRef.current) commitEdit(conversationId, item, (text) => saveRef.current(item.field.id, text)); };
    const forget = setSaver(conversationId, saveAll);
    return () => { saveAll(); forget(); };
  }, [conversationId]);

  useEffect(() => { liftOthers(conversationId); }, [conversationId]);
  // A later status change ends the stop. One raised from the list or by a saved reply takes the status it is first seen at.
  const standing = stopOf(conversationId);
  useEffect(() => {
    if (!standing || !status) return;
    standing.status ??= status;
    if (standing.status !== status) lift(conversationId);
  }, [conversationId, status, standing]);

  // Another person or an agent may have written a value: it is read again once the conversation changed.
  useEffect(() => {
    let seen = client.getQueryData<Conversation>(['conversations', 'one', conversationId])?.updated_at;
    return client.getQueryCache().subscribe((event) => {
      const key = event.query.queryKey;
      if (event.type !== 'updated' || event.action.type !== 'success' || key[0] !== 'conversations' || key[1] !== 'one' || key[2] !== conversationId) return;
      const at = (event.query.state.data as Conversation | undefined)?.updated_at;
      if (seen !== undefined && at !== seen) void client.invalidateQueries({ queryKey: valuesKey(conversationId) });
      seen = at;
    });
  }, [client, conversationId]);

  useEffect(() => holdStatusForSaves(client), [client]);

  // Which control asked for the status: the card's button repeats it the same way.
  useEffect(() => {
    const press = (event: MouseEvent) => {
      const target = event.target as Element;
      if (target.closest?.('.status-pick')) notePress('details');
      else if (target.closest?.('.status-button')) notePress('header');
    };
    document.addEventListener('click', press, true);
    return () => document.removeEventListener('click', press, true);
  }, []);

  // A status change the server refused for an empty needed field, from the header, the keyboard or the details.
  useEffect(() => client.getMutationCache().subscribe((event) => {
    if (event.type !== 'updated' || (event.action.type !== 'error' && event.action.type !== 'success')) return;
    const variables = event.mutation.state.variables as { conversationId?: string; changes?: UpdateConversationRequest } | undefined;
    const changes = variables?.changes;
    if (variables?.conversationId !== conversationId || !changes?.status) return;
    // The status went through: a later refusal is no longer about the reply just sent.
    if (event.action.type === 'success') { if (sendingFor === conversationId) markSending(undefined); return; }
    if (!needsFields(event.action.error)) return;
    // Held here, not by the server: a save was refused (the field says so), or a press repeated one that waits.
    const { held } = (event.action.error as { detail?: { held?: string } }).detail ?? {};
    if (held !== undefined) {
      if (held) { markSending(undefined); revealField(held); }
      return;
    }
    const wasSending = sendingFor === conversationId;
    markSending(undefined);
    void client.invalidateQueries({ queryKey: valuesKey(conversationId) });
    void client.invalidateQueries({ queryKey: fieldsKey });
    const verb = changes.status === 'closed' ? 'close' as const : 'resolve' as const;
    const open = client.getQueryData<Conversation>(['conversations', 'one', conversationId]);
    const tells = changes.notify !== false && open !== undefined && noticesOf(open)?.includes(changes.status as never);
    const headerPressed = lastPress === 'header';
    const sent = wasSending;
    raise({
      conversationId, verb, missing: missingOf(event.action.error, conversationId), status: latest.current.status,
      // A refusal after the reply left is said above the box; the details card waits for Fill it in.
      details: !sent,
      label: verb === 'close' ? m.close : tells ? m.resolveAndTell : m.resolve,
      composer: sent ? { kind: 'sent-open' } : undefined,
      run: (update) => {
        const header = headerPressed && !sent && changes.status === 'resolved' && changes.notify !== false
          ? document.querySelector<HTMLElement>('.timeline-actions .status-button:not(.spam-button)') : null;
        if (header) header.click();
        else return update?.(conversationId, changes);
      },
    });
  }), [client, conversationId]);

  const stop = stopOf(conversationId);
  const shownStop = stop?.details ? stop : undefined;
  const filled = (item: FieldValue) => {
    const edit = editOf(conversationId, item.field.id);
    if (edit && !(item.field.type === 'dropdown' && edit.failed)) {
      return !edit.failed && (item.field.type === 'number' ? Boolean(numberOf(edit.text)) : edit.text.trim() !== '');
    }
    return item.value !== null;
  };
  const left = shownStop ? shownStop.missing.filter((field) => { const item = items.find((each) => each.field.id === field.id); return !item || !filled(item); }) : [];
  const focusField = (fieldId?: string) => { if (fieldId) document.getElementById(controlOf(fieldId))?.focus({ preventScroll: true }); };

  // A new stop opens the drawer, brings the card to the top and the first empty field into focus.
  const raised = shownStop;
  const read = Boolean(values.data);
  useEffect(() => {
    if (!raised || !read) return undefined;
    // The drawer closes when another conversation is opened, after this block is drawn: the wait comes first.
    const timer = setTimeout(() => {
      openDetails();
      requestAnimationFrame(() => {
        card.current?.scrollIntoView?.({ block: 'start' });
        focusField(raised.missing.find((field) => { const item = itemsRef.current.find((each) => each.field.id === field.id); return !item || item.value === null; })?.id);
      });
    }, 30);
    return () => clearTimeout(timer);
    // Only a new stop moves the focus, not a later render.
  }, [raised, read]);

  useEffect(() => {
    if (values.data && section.current) { drawnOnce = true; lastHeight = section.current.offsetHeight || lastHeight; }
  });

  // With no field in the workspace there is nothing to say, not even that the values could not be read.
  if (values.isError && definitions.data?.items.length !== 0) {
    return <section className="details-section" aria-labelledby="details-fields"><h2 id="details-fields">{m.fields}</h2>
      <p className="error-copy" role="alert">{m.loadFailed} <button type="button" className="link-button" onClick={() => void values.refetch()}>{m.tryAgain}</button></p></section>;
  }
  if (!values.data) {
    if (values.isError) return null;
    const active = definitions.data?.items.filter((field) => !field.archived_at) ?? [];
    if (!drawnOnce || active.length === 0) return null;
    return <section className="details-section" aria-labelledby="details-fields" style={active.length > folded ? { minHeight: lastHeight } : undefined}>
      <h2 id="details-fields">{m.fields}</h2>
      <div className="cf-list" aria-busy="true">{active.slice(0, folded).map((field) => <div className="cf-row" key={field.id} data-stack={field.name.length > 24 || undefined}><span className="cf-name">{field.name}</span></div>)}</div>
    </section>;
  }
  const definitionOf = (fieldId: string) => definitions.data?.items.find((field) => field.id === fieldId);
  const ordered = [...items.filter((item) => !item.field.archived), ...items.filter((item) => item.field.archived)];
  const visible = canEdit ? ordered : ordered.filter((item) => item.value !== null);
  if (visible.length === 0) return null;
  const folding = canEdit && visible.length > folded;
  const keep = (item: FieldValue) => item.value !== null || item.field.required_on_close || touched.has(item.field.id) || Boolean(editOf(conversationId, item.field.id));
  const hidden = folding ? visible.filter((item) => !keep(item)).length : 0;
  const rows = folding && !open ? visible.filter(keep) : visible;

  const press = async () => {
    if (!shownStop || busy) return;
    if (left.length > 0) {
      const at = left.findIndex((field) => controlOf(field.id) === document.activeElement?.id);
      focusField(left[(at + 1) % left.length]?.id);
      return;
    }
    setBusy(true);
    const refused = await flushSaves(conversationId);
    setBusy(false);
    if (refused !== undefined) { focusField(refused); return; }
    const run = shownStop.run;
    lift(conversationId);
    await Promise.resolve(run(latest.current.onUpdate)).catch(() => undefined);
  };
  const ending = (value: Stop) => (value.label === m.applyActions ? m.thenApply : value.verb === 'close' ? m.thenClose : value.verb === 'send' ? m.thenSend : m.thenResolve);
  const missingLine = (fieldId: string) => (shownStop && left.some((field) => field.id === fieldId) ? (shownStop.verb === 'close' ? m.fillToClose : m.fillToResolve) : undefined);
  // The names the card asks for are those still empty.
  const ask = left.map((field) => field.name);

  return <section className="details-section" aria-labelledby="details-fields" ref={section}>
    <h2 id="details-fields" tabIndex={-1} ref={heading}>{m.fields}</h2>
    {shownStop && <StopCard key={`${shownStop.verb}:${shownStop.label}`} cardRef={card} ready={left.length === 0}
      actions={<button type="button" aria-disabled={left.length > 0 || undefined} aria-busy={busy || undefined} onClick={() => void press()}>{busy ? m.resolving : shownStop.label}</button>}>
      {left.length === 0 ? m.allFilled : <>{m.fillIn}<Names names={ask} />{ending(shownStop)}</>}
    </StopCard>}
    <div className="cf-list">
      {rows.map((item) => {
        const { field } = item;
        if (field.archived) {
          return <div className="cf-row cf-gone" data-stack key={field.id}><span className="cf-name">{m.archived(field.name)}</span>
            <div className="cf-archived"><span className="cf-value">{item.field.type === 'date' && item.value ? dayText(item.value) : item.value}</span>
              {canEdit && <button type="button" className="icon-button" aria-label={m.clear(field.name)} data-tip={m.clearValue} onClick={() => setClearing(field.id)}><XIcon /></button>}</div>
            {clearing === field.id && <div className="cf-confirm" role="group" aria-label={m.clear(field.name)}><span>{m.clearConfirm}</span>
              <span className="button-row">
                <button type="button" className="danger-action" onClick={() => { setClearing(undefined); save(field.id, ''); heading.current?.focus(); }}>{m.deleteValue}</button>
                <button type="button" autoFocus onClick={() => setClearing(undefined)}>{m.keep}</button></span></div>}
            {editOf(conversationId, field.id)?.failed && <p className="cf-under error-copy" role="alert">{m.notSavedPick}</p>}
          </div>;
        }
        if (!canEdit) {
          return <div className="cf-row" key={field.id} data-stack={stacked(item) || undefined}>
            <span className="cf-name">{field.name}</span><span className="cf-value">{field.type === 'date' && item.value ? dayText(item.value) : item.value}</span></div>;
        }
        return <FieldRow key={field.id} value={item} definition={definitionOf(field.id)} conversationId={conversationId} controlId={controlOf(field.id)}
          missing={missingLine(field.id)} save={(text) => save(field.id, text)} />;
      })}
    </div>
    {hidden > 0 && <button type="button" className="link-button cf-all" aria-expanded={open}
      onClick={() => { showAll = !open; setOpen(!open); }}>{open ? m.hideEmpty : m.showEmpty(hidden)}</button>}
  </section>;
}

// How many values of a ticket that fit no field show before Show more, and how much of a long one.
const originShown = 3;
const originLength = 300;

type OriginProps = { id: string; values?: { name: string; label?: string; value?: unknown }[] };

export function OriginValues(props: OriginProps) {
  return useContext(QueryClientContext) ? <Unmapped {...props} /> : <Values values={props.values ?? []} />;
}

// A row of the list comes without them: they are read from the conversation itself, which the inbox has fetched.
function Unmapped({ id, values }: OriginProps) {
  const detail = useQuery<Conversation>({ queryKey: ['conversations', 'one', id], queryFn: skipToken });
  // The group it was in at the source (#442), while it is not the group it is in now.
  const was = detail.data?.origin?.group as { id: string; name: string } | undefined;
  return <>
    {was && was.name !== detail.data?.group?.name && <dl className="cf-origin"><div><dt>{m.groupInFreshdesk}</dt><dd>{was.name || was.id}</dd></div></dl>}
    <Values values={detail.data?.origin?.custom_fields ?? values ?? []} />
  </>;
}

function Values({ values }: { values: NonNullable<OriginProps['values']> }) {
  const [open, setOpen] = useState(false);
  const [full, setFull] = useState<ReadonlySet<number>>(new Set());
  const shown = open ? values : values.slice(0, originShown);
  if (values.length === 0) return null;
  return <>
    <dl className="cf-origin">{shown.map((item, at) => {
      const text = typeof item.value === 'string' ? item.value : JSON.stringify(item.value);
      const cut = text.length > originLength && !full.has(at);
      return <div key={item.name}><dt>{item.label || item.name}</dt><dd>{cut ? `${text.slice(0, originLength)}…` : text}
        {cut && <> <button type="button" className="link-button" onClick={() => setFull(new Set([...full, at]))}>{m.showAll}</button></>}</dd></div>;
    })}</dl>
    {!open && values.length > originShown && <button type="button" className="link-button cf-all" onClick={() => setOpen(true)}>{m.showMore(values.length - originShown)}</button>}
  </>;
}
