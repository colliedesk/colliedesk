import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { ConflictError, InvalidRequestError } from '../../../api/client';
import type { ConversationField, FieldChange, NewField } from '../../../api/conversation-fields';
import { HelpTip } from '../../../ui/help-tip';
import { OrderAnnouncement, OrderButtons } from '../../kb/order-buttons';
import type { Step } from '../../kb/order-buttons';
import { RowMenu } from '../row-menu';
import { FieldDialog } from './field-dialog';
import { fieldsSettingsMessages as m } from './messages';
import './fields-settings.css';

export interface FieldsSectionProps {
  fields: ConversationField[];
  limit: number;
  canEdit: boolean;
  // The way to the Freshdesk import, for a person who may run one.
  importLink?: ReactNode;
  onCreate: (value: NewField) => Promise<unknown>;
  // Resolves with the field as stored.
  onChange: (id: string, value: FieldChange) => Promise<ConversationField>;
  onDelete: (id: string) => Promise<unknown>;
  // Reads the fields again.
  onReload: () => Promise<unknown>;
  // Opens the inbox on the conversations holding a value of the field.
  onShow?: (id: string) => void;
}

const reason = (error: unknown) => (error instanceof InvalidRequestError ? error.message : m.failed);
const codeOf = (error: unknown) => (error instanceof ConflictError ? error.detail?.code : undefined);

// The list of the team's fields in their order, with the archived ones behind a button.
export function FieldsSection({ fields, limit, canEdit, importLink, onCreate, onChange, onDelete, onReload, onShow }: FieldsSectionProps) {
  const id = useId();
  const [editing, setEditing] = useState<string | 'new'>();
  // A reload after someone else's change opens the dialog anew, on what is stored.
  const [reloads, setReloads] = useState(0);
  const [status, setStatus] = useState<{ text: string; undo?: ConversationField }>();
  const [problem, setProblem] = useState<string>();
  const [announcement, setAnnouncement] = useState('');
  const [confirming, setConfirming] = useState<string>();
  const [showArchived, setShowArchived] = useState(false);
  const [busy, setBusy] = useState(false);
  const statusLine = useRef<HTMLParagraphElement>(null);
  const [toStatus, setToStatus] = useState(false);
  useEffect(() => { if (toStatus) { setToStatus(false); statusLine.current?.focus(); } }, [toStatus]);
  const active = fields.filter((field) => !field.archived_at);
  const archived = fields.filter((field) => field.archived_at);
  const full = active.length >= limit;
  const edited = fields.find((field) => field.id === editing);

  // One change at a time; what it says goes to the status line, which takes the focus when the row is gone.
  const act = async (work: () => Promise<void>, focus = true) => {
    if (busy) return;
    setBusy(true);
    setProblem(undefined);
    setStatus(undefined);
    try {
      await work();
      if (focus) setToStatus(true);
    } catch (error) {
      setProblem(reason(error));
      await onReload().catch(() => undefined);
    } finally {
      setBusy(false);
    }
  };
  const change = (field: ConversationField, value: Omit<FieldChange, 'updated_at'>) => onChange(field.id, { updated_at: field.updated_at, ...value });
  const archive = (field: ConversationField) => void act(async () => {
    const stored = await change(field, { archived: true });
    setStatus({ text: m.archived(field.name), undo: stored });
  });
  const restore = (field: ConversationField) => void act(async () => {
    try {
      await change(field, { archived: false });
      setStatus({ text: m.restored(field.name) });
    } catch (error) {
      if (codeOf(error) !== 'field_name_taken') throw error;
      setProblem(m.restoreTaken(field.name));
    }
  });
  const remove = (field: ConversationField) => void act(async () => {
    try {
      await onDelete(field.id);
      setStatus({ text: m.deleted(field.name) });
    } catch (error) {
      if (codeOf(error) !== 'field_in_use') throw error;
      setProblem(m.inUse);
      await onReload();
    } finally {
      setConfirming(undefined);
    }
  });
  const move = async (field: ConversationField, step: Step) => {
    const to = active[active.findIndex((each) => each.id === field.id) + step];
    if (to) await change(field, { position: to.position });
  };
  const moveFromMenu = (field: ConversationField, step: Step) => void act(async () => {
    await move(field, step);
    setAnnouncement(m.moved(field.name, active.findIndex((each) => each.id === field.id) + step + 1, active.length));
  }, false);

  const add = <button type="button" className="primary-action" disabled={full} aria-describedby={full ? `${id}-head` : undefined} onClick={() => setEditing('new')}>{m.addField}</button>;
  const meta = (field: ConversationField) => <span className="fields-meta" id={`${id}-meta-${field.id}`}>
    {field.required_on_close && <><b>{m.needed}</b> · </>}
    {m.types[field.type]}{field.type === 'dropdown' && ` · ${m.options(field.options.filter((option) => !option.archived).length)}`}
    {field.imported_from === 'freshdesk' && ` · ${m.fromFreshdesk}`}</span>;
  const count = (field: ConversationField) => <span className="fields-count" id={`${id}-count-${field.id}`}>{field.conversations ? m.conversations(field.conversations) : m.notUsed}</span>;

  const row = (field: ConversationField) => <li className="fields-row" key={field.id}>
    {canEdit && !field.archived_at
      ? <button type="button" className="fields-main" aria-label={m.edit(field.name)} aria-describedby={`${id}-meta-${field.id} ${id}-count-${field.id}`} onClick={() => setEditing(field.id)}>
        <span className="fields-name">{field.name}</span>{meta(field)}</button>
      : <div className="fields-main"><span className="fields-name">{field.name}</span>{meta(field)}</div>}
    {count(field)}
    {canEdit && (field.archived_at
      ? <button type="button" aria-label={m.restoreName(field.name)} disabled={busy} onClick={() => restore(field)}>{m.restore}</button>
      : <>
        <OrderButtons ids={active.map((each) => each.id)} id={field.id} name={field.name} busy={busy} onAnnounce={setAnnouncement}
          onMove={(next) => move(field, next.indexOf(field.id) > active.findIndex((each) => each.id === field.id) ? 1 : -1)} />
        <RowMenu label={field.name} items={[
          { key: 'edit', label: m.editItem, onSelect: () => setEditing(field.id) },
          ...(field.conversations && onShow ? [{ key: 'show', label: m.show, onSelect: () => onShow(field.id) }] : []),
          ...(field !== active[0] ? [{ key: 'up', label: m.moveUp, onSelect: () => moveFromMenu(field, -1) }] : []),
          ...(field !== active.at(-1) ? [{ key: 'down', label: m.moveDown, onSelect: () => moveFromMenu(field, 1) }] : []),
          { key: 'archive', label: m.archive, onSelect: () => archive(field) },
          ...(field.conversations ? [] : [{ key: 'delete', label: m.delete, danger: true, onSelect: () => setConfirming(field.id) }]),
        ]} />
      </>)}
    {confirming === field.id && <div className="import-confirm fields-confirm" role="group" aria-label={m.deleteName(field.name)}>
      <p>{m.confirmDelete}</p>
      <div className="button-row"><button type="button" className="danger-action" disabled={busy} onClick={() => remove(field)}>{m.deleteField}</button>
        <button type="button" className="ghost" autoFocus onClick={() => setConfirming(undefined)}>{m.cancel}</button></div></div>}
  </li>;

  return <section className="settings-card" aria-label={m.listName}>
    {fields.length > 0 && <div className="fields-head"><span id={`${id}-head`}>{!canEdit ? m.readOnly(active.length) : full ? m.full(active.length, limit) : m.count(active.length)}</span>{canEdit && add}</div>}
    {/* The line stays in the page, so a screen reader hears each new one. */}
    <p ref={statusLine} tabIndex={-1} role="status" className={status ? 'fields-status' : 'sr-only'}>{status && <><span>{status.text}</span>
      {status.undo && <button type="button" onClick={() => restore(status.undo!)}>{m.undo}</button>}</>}</p>
    <OrderAnnouncement message={announcement} />
    {problem && <p role="alert" className="error-copy">{problem}</p>}
    <div className="settings-body settings-rows">
      {fields.length === 0 ? <div className="fields-empty"><h2>{m.emptyTitle}</h2><p>{m.emptyBody}</p>
        {canEdit && <div className="button-row">{add}{importLink && <>{importLink}<HelpTip label={m.importLink} text={m.importTip} /></>}</div>}</div>
        : <ol className="fields-list">{active.map(row)}</ol>}
    </div>
    {archived.length > 0 && <>
      <div className="fields-foot"><button type="button" aria-expanded={showArchived} onClick={() => setShowArchived(!showArchived)}>{m.archivedList(archived.length)}</button></div>
      {showArchived && <div className="settings-body settings-rows"><ol className="fields-list">{archived.map(row)}</ol></div>}
    </>}
    {(editing === 'new' || (edited && !edited.archived_at)) && <FieldDialog key={`${editing}:${reloads}`} field={edited}
      names={active.filter((field) => field.id !== editing).map((field) => field.name)} onClose={() => setEditing(undefined)}
      onCreate={async (value) => { await onCreate(value); setProblem(undefined); setStatus({ text: m.added(value.name) }); }}
      onChange={async (value) => { const stored = await onChange(edited!.id, value); setProblem(undefined); setStatus({ text: m.saved(stored.name) }); }}
      onReload={() => void onReload().then(() => setReloads((current) => current + 1))} />}
  </section>;
}
