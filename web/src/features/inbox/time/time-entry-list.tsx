import { useQuery } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { formatMonthDay, stampTitle } from '../../../lib/format-date';
import { formatMinutes } from '../../../lib/format-minutes';
import { PenIcon, Icon } from '../../../ui/icons';
import { timeApi } from './time-api';
import type { TimeEntry } from './time-api';
import { EditTimeForm } from './time-edit-form';
import { timeMessages as m } from './time-messages';

const shownAtOnce = 5;
// The settings pages have this icon too; drawn here, this part does not pull their file in.
const TrashIcon = () => <Icon><path d="M3 6h18M8 6V4h8v2M6 6l1 14h10l1-14" /></Icon>;

const newestFirst = (items: TimeEntry[]) => [...items].reverse().sort((a, b) => Date.parse(b.executed_at) - Date.parse(a.executed_at));

interface EntryProps {
  entry: TimeEntry;
  timezone: string;
  deleted?: boolean;
  // While another entry is being saved, its form stays: no second one opens over it.
  busy?: boolean;
  problem?: string;
  onEdit?: () => void;
  onDelete?: () => void;
  onRestore?: () => void;
}

function Entry({ entry, timezone, deleted, busy, problem, onEdit, onDelete, onRestore }: EntryProps) {
  const [open, setOpen] = useState(false);
  const duration = formatMinutes(entry.minutes);
  const day = formatMonthDay(entry.executed_at, timezone);
  const long = entry.note.length > 120 || entry.note.split('\n').length > 3;
  return <li className="time-entry" data-deleted={deleted || undefined}>
    <div className="time-entry-head">
      <strong>{duration}</strong>
      <time dateTime={entry.executed_at} title={stampTitle(entry.executed_at, timezone)}>{day}</time>
      {entry.editable && <span className="time-entry-actions">
        {onEdit && <button type="button" className="icon-button" data-edit={entry.id} aria-label={m.editEntry(duration, day)} data-tip={m.edit} disabled={busy} onClick={onEdit}><PenIcon /></button>}
        {onDelete && <button type="button" className="icon-button" aria-label={m.deleteEntry(duration, day)} data-tip={m.delete} onClick={onDelete}><TrashIcon /></button>}
        {onRestore && <button type="button" className="link-button" aria-label={m.restoreEntry(duration, day)} onClick={onRestore}>{m.restore}</button>}
      </span>}
    </div>
    <p className="time-entry-who">{entry.agent_name || m.unknownAgent}{entry.token_label ? m.via(entry.token_label) : ''}{entry.billable ? '' : ` · ${m.notBillable}`}{entry.imported ? ` · ${m.imported}` : ''}
      {entry.updated_at && <> · <span title={stampTitle(entry.updated_at, timezone)}>{m.edited}</span></>}</p>
    {entry.note && <p className="time-entry-note" data-clamped={(long && !open) || undefined}>{entry.note}</p>}
    {long && <button type="button" className="link-button" aria-expanded={open} onClick={() => setOpen((now) => !now)}>{open ? m.showLess : m.showMore}</button>}
    {problem && <p role="alert" className="error-copy">{problem}</p>}
  </li>;
}

interface TimeEntryListProps {
  conversationId: string;
  items: TimeEntry[];
  deletedCount: number;
  // Whether this person may change conversations, so may see and restore what was deleted.
  logs: boolean;
  today: string;
  timezone: string;
  // Each rejects when the server did not do it; the entry says so.
  onDelete: (entry: TimeEntry) => Promise<unknown>;
  onRestore: (entry: TimeEntry) => Promise<unknown>;
  onSaved: (entry: TimeEntry) => void;
  onEditClosed: (entryId: string) => void;
}

export function TimeEntryList({ conversationId, items, deletedCount, logs, today, timezone, onDelete, onRestore, onSaved, onEditClosed }: TimeEntryListProps) {
  const [all, setAll] = useState(false);
  const [editing, setEditing] = useState<string>();
  const [saving, setSaving] = useState(false);
  const [deletedOpen, setDeletedOpen] = useState(false);
  const [failed, setFailed] = useState<{ id: string; text: string }>();
  const running = useRef(new Set<string>());
  const deleted = useQuery({ queryKey: ['time-entries', conversationId, 'deleted'], queryFn: () => timeApi.deleted(conversationId), enabled: deletedOpen });
  const sorted = newestFirst(items);

  const act = async (entry: TimeEntry, change: (entry: TimeEntry) => Promise<unknown>, otherwise: string) => {
    if (running.current.has(entry.id)) return;
    running.current.add(entry.id);
    setFailed(undefined);
    try {
      await change(entry);
    } catch {
      setFailed({ id: entry.id, text: otherwise });
    } finally {
      running.current.delete(entry.id);
    }
  };
  const close = (entryId: string) => {
    setEditing(undefined);
    onEditClosed(entryId);
  };
  const problemOf = (entry: TimeEntry) => (failed?.id === entry.id ? failed.text : undefined);

  return <>
    {sorted.length > 0 && <ul className="time-list" aria-label={m.entries}>
      {(all ? sorted : sorted.slice(0, shownAtOnce)).map((entry) => (editing === entry.id
        ? <li className="time-entry" key={entry.id}>
          <EditTimeForm entry={entry} label={m.editEntry(formatMinutes(entry.minutes), formatMonthDay(entry.executed_at, timezone))} today={today} timezone={timezone} onSaving={setSaving}
            onSaved={(saved) => { setEditing(undefined); onSaved(saved); }} onCancel={() => close(entry.id)} />
        </li>
        : <Entry key={entry.id} entry={entry} timezone={timezone} busy={saving} problem={problemOf(entry)} onEdit={() => setEditing(entry.id)}
          onDelete={() => void act(entry, onDelete, m.notDeleted)} />))}
    </ul>}
    <div className="time-foot">
      {sorted.length > shownAtOnce && <button type="button" className="link-button" onClick={() => setAll((now) => !now)}>{all ? m.showFewer : m.showAll(sorted.length)}</button>}
      {logs && deletedCount > 0 && <button type="button" className="link-button" aria-expanded={deletedOpen} onClick={() => setDeletedOpen((now) => !now)}>{m.deletedCount(deletedCount)}</button>}
    </div>
    {logs && deletedOpen && deletedCount > 0 && <>
      {deleted.isPending && <p role="status" className="time-entry-who">{m.loading}</p>}
      {deleted.isError && <p role="alert" className="error-copy property-error">{m.deletedNotLoaded}{' '}
        <button type="button" className="link-button" onClick={() => void deleted.refetch()}>{m.tryAgain}</button></p>}
      {deleted.data && <ul className="time-list" aria-label={m.deletedEntries}>
        {newestFirst(deleted.data.items).map((entry) => <Entry key={entry.id} entry={entry} timezone={timezone} deleted problem={problemOf(entry)}
          onRestore={() => void act(entry, onRestore, m.notRestored)} />)}
      </ul>}
    </>}
  </>;
}
