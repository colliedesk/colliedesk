import { QueryClientContext, useQuery, useQueryClient } from '@tanstack/react-query';
import { useContext, useEffect, useId, useRef, useState } from 'react';
import { api } from '../../../api/client';
import { formatMinutes } from '../../../lib/format-minutes';
import { useHolds } from '../../../lib/permissions-context';
import { isTyping } from '../../../lib/typing-target';
import { zonedDay } from '../../../lib/zoned-day';
import { ChevronDownIcon } from '../../../ui/icons';
import { readTimeEntries, timeApi } from './time-api';
import type { TimeEntry, TimeEntryList as List } from './time-api';
import { TimeEntryList } from './time-entry-list';
import { timeMessages as m } from './time-messages';
import { NewTimeForm } from './time-new-form';
import './time.css';

interface TimeLogProps { conversationId?: string; timezone: string }

// The conversations whose entries this person opened; they open again as they were left.
const opened = new Set<string>();

// What just happened, with its way back.
interface Said { text: string; entry?: TimeEntry; undo?: 'delete' | 'restore'; failed?: string }

type Focus = 'time' | 'undo' | 'submit' | { edit: string };

export function TimeLog(props: TimeLogProps) {
  // Details drawn without the app's query cache have nothing to read the entries with.
  return useContext(QueryClientContext) ? <LiveTimeLog {...props} /> : null;
}

function LiveTimeLog({ conversationId, timezone }: TimeLogProps) {
  const logs = useHolds()('conversations:update');
  const client = useQueryClient();
  // The inbox asks for these with the conversation it opens; this reads the same answer.
  const list = useQuery({ queryKey: ['time-entries', conversationId], queryFn: () => api.timeEntries(conversationId!), enabled: Boolean(conversationId), select: readTimeEntries });
  const [open, setOpen] = useState(() => Boolean(conversationId) && opened.has(conversationId!));
  const [said, setSaid] = useState<Said>();
  const [undoing, setUndoing] = useState(false);
  const running = useRef(false);
  const [focus, setFocus] = useState<Focus>();
  const root = useRef<HTMLDivElement>(null);
  const labelId = useId();
  const totalId = useId();
  const panelId = useId();
  const items = list.data?.items ?? [];
  const today = zonedDay(new Date().toISOString(), timezone);

  // Runs after the render that enables or draws what gets the focus.
  useEffect(() => {
    if (!focus) return;
    const find = (selector: string) => root.current?.querySelector<HTMLElement>(selector);
    const field = () => find(':scope > form .time-row input');
    let target = focus === 'time' ? field() : focus === 'undo' ? find('.time-said button') : focus === 'submit' ? find(':scope > form button[type="submit"]') : find(`[data-edit="${focus.edit}"]`);
    if (!target && typeof focus !== 'string') {
      // A restored entry is not drawn until the list holds it; one behind Show all, or a closed list, leaves the field.
      if (open && !items.some((item) => item.id === focus.edit)) return;
      target = field();
    }
    // The answer can come after the person has moved on: the focus is given back only if it has nowhere else to be,
    // never taken from a reply being typed or from another field here.
    const active = document.activeElement;
    const free = !active || active === document.body || (root.current?.contains(active) && (!isTyping(active) || (active as HTMLInputElement).disabled));
    if (free) target?.focus();
    setFocus(undefined);
  }, [focus, open, items]);

  // The message of an unconfirmed save sends the person to the list: it is shown.
  const show = () => {
    opened.add(conversationId!);
    setOpen(true);
  };
  const toggle = () => {
    if (open) opened.delete(conversationId!); else opened.add(conversationId!);
    setOpen(!open);
  };

  const reread = () => {
    void client.invalidateQueries({ queryKey: ['time-report'] });
    return client.invalidateQueries({ queryKey: ['time-entries', conversationId] });
  };
  // The list shows a change at once, then is read again; the report counts it the next time it is looked at.
  const change = (next: (old: List) => List) => {
    client.setQueryData<List>(['time-entries', conversationId], (old) => old && next(old));
    void reread();
  };
  const without = (old: List, id: string) => old.items.filter((item) => item.id !== id);
  const added = (entry: TimeEntry, restored = false) => change((old) => ({ items: [...without(old, entry.id), entry], deleted_count: Math.max(0, old.deleted_count - (restored ? 1 : 0)) }));
  const removed = (entry: TimeEntry) => change((old) => ({ items: without(old, entry.id), deleted_count: old.deleted_count + 1 }));
  const saved = (entry: TimeEntry) => change((old) => ({ ...old, items: old.items.map((item) => (item.id === entry.id ? entry : item)) }));

  const restore = async (entry: TimeEntry) => {
    await timeApi.restore(entry.conversation_id, entry.id);
    added(entry, true);
    setSaid({ text: m.restored(formatMinutes(entry.minutes)) });
    setFocus(open ? { edit: entry.id } : 'time');
  };
  const remove = async (entry: TimeEntry) => {
    await timeApi.remove(entry.conversation_id, entry.id);
    removed(entry);
    setSaid({ text: m.deletedSaid(formatMinutes(entry.minutes)), entry, undo: 'restore' });
    setFocus('undo');
  };
  const undo = async () => {
    if (!said?.entry || !said.undo || running.current) return;
    running.current = true;
    setUndoing(true);
    setSaid({ ...said, failed: undefined });
    try {
      await (said.undo === 'delete' ? remove(said.entry) : restore(said.entry));
    } catch {
      setSaid({ ...said, failed: said.undo === 'delete' ? m.notDeleted : m.notRestored });
    } finally {
      running.current = false;
      setUndoing(false);
    }
  };

  const showLogged = items.length > 0 || (logs && (list.data?.deleted_count ?? 0) > 0);
  if (!logs && !showLogged && !list.isError) return null;
  return <div ref={root} className="time-log" role="group" aria-label={m.timeLogged}>
    {logs && <>
      <NewTimeForm conversationId={conversationId} today={today} timezone={timezone} onUnconfirmed={reread}
        onFailed={(unconfirmed) => {
          if (unconfirmed) show();
          setFocus('submit');
        }}
        onLogged={(entry) => {
          added(entry);
          setSaid({ text: m.logged(formatMinutes(entry.minutes)), entry, undo: 'delete' });
          setFocus('time');
        }} />
      {/* Always there, so what is said in it is announced. Not a status: the page's one status is what the reply box says. */}
      <p className="time-said" aria-live="polite">{said && <><span>{said.text}</span>
        {said.undo && <> <button type="button" className="link-button" aria-disabled={undoing || undefined} onClick={() => void undo()}>{m.undo}</button></>}</>}</p>
      {said?.failed && <p role="alert" className="error-copy">{said.failed}</p>}
    </>}
    {list.isError && <p role="alert" className="error-copy property-error">{m.notLoaded}{' '}
      <button type="button" className="link-button" onClick={() => void list.refetch()}>{m.tryAgain}</button></p>}
    {showLogged && <>
      <div className="property-row"><span id={labelId}>{m.loggedLabel}</span>
        <button type="button" className="time-total" id={totalId} aria-labelledby={`${labelId} ${totalId}`} aria-expanded={open} aria-controls={open ? panelId : undefined} onClick={toggle}>
          <span>{formatMinutes(items.reduce((sum, item) => sum + item.minutes, 0))}</span><ChevronDownIcon />
        </button></div>
      {open && <div className="time-panel" id={panelId}>
        <TimeEntryList conversationId={conversationId!} items={items} deletedCount={list.data?.deleted_count ?? 0} logs={logs} today={today} timezone={timezone}
          onDelete={remove} onRestore={restore} onEditClosed={(id) => setFocus({ edit: id })}
          onSaved={(entry) => {
            saved(entry);
            setSaid({ text: m.saved(formatMinutes(entry.minutes)) });
            setFocus({ edit: entry.id });
          }} />
      </div>}
    </>}
  </div>;
}
