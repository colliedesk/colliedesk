import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { createHeld } from '../../../api/use-held-create';
import { formatMinutes } from '../../../lib/format-minutes';
import { timeApi } from './time-api';
import type { NewTimeEntry, TimeEntry } from './time-api';
import { DurationRow, TimeMore, onEscape } from './time-fields';
import type { FieldProblem } from './time-fields';
import { timeMessages as m } from './time-messages';
import { checkDuration, dayProblem, firstDay, isRefusal, noonOf, refusalOf } from './time-rules';

interface Draft { time: string; note: string; billable: boolean; day?: string }

// What was typed and not logged stays with its conversation while the app is open; nothing is kept in the browser.
const drafts = new Map<string, Draft>();
// The billable choice of the last entry logged, for the next one.
let lastBillable = true;
const emptyDraft = (): Draft => ({ time: '', note: '', billable: lastBillable });
// A save goes on when its conversation is left: its keys and its answer are held here, so the form opened again shows
// it saving and cannot send it a second time. Dropping the draft ends that press: the same time logged later is new.
const presses = new Map<string, Map<string, string>>();
const sending = new Map<string, Promise<TimeEntry>>();

interface NewTimeFormProps {
  conversationId?: string;
  today: string;
  timezone: string;
  onLogged: (entry: TimeEntry) => void;
  // Reads the entries again after a save no answer spoke for; done before the failure is told.
  onUnconfirmed: () => Promise<unknown>;
  // Called when a save failed, to put the focus back on the button once it is enabled again.
  onFailed: (unconfirmed: boolean) => void;
}

export function NewTimeForm({ conversationId, today, timezone, onLogged, onUnconfirmed, onFailed }: NewTimeFormProps) {
  const [draft, setDraft] = useState<Draft>(() => (conversationId && drafts.get(conversationId)) || emptyDraft());
  const [problem, setProblem] = useState<FieldProblem>();
  const [saving, setSaving] = useState(() => Boolean(conversationId) && sending.has(conversationId!));
  const [focused, setFocused] = useState(false);
  const [picked, setPicked] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const dayInput = useRef<HTMLInputElement>(null);
  const hintId = useId();
  const errorId = useId();
  const dayId = useId();
  const dayErrorId = useId();
  // Stable for the date field's life: it takes the focus only when Today was just pressed, not each time it is drawn.
  const focusDay = useRef(false);
  const drawnDay = useCallback((node: HTMLInputElement | null) => {
    dayInput.current = node;
    if (node && focusDay.current) {
      focusDay.current = false;
      node.focus();
    }
  }, []);

  const change = (next: Partial<Draft>) => {
    const value = { ...draft, ...next };
    setDraft(value);
    if (conversationId) drafts.set(conversationId, value);
    // An error is about what was typed; changing that field answers it.
    if (problem && (problem.field === 'save' || (problem.field === 'time' && 'time' in next) || (problem.field === 'day' && 'day' in next))) setProblem(undefined);
  };
  const reset = () => {
    if (conversationId) drafts.delete(conversationId);
    setDraft(emptyDraft());
    setPicked(false);
    setProblem(undefined);
  };
  const cancel = () => {
    if (conversationId) presses.delete(conversationId);
    reset();
    input.current?.focus();
  };
  const submit = () => {
    // The map says a save runs before the next render does.
    if (!conversationId || saving || sending.has(conversationId)) return;
    const { minutes, problem: wrong } = checkDuration(draft.time);
    if (wrong !== undefined) {
      setProblem({ field: 'time', text: wrong });
      input.current?.focus();
      return;
    }
    const wrongDay = draft.day === undefined ? undefined : dayProblem(draft.day, today);
    if (wrongDay) {
      setProblem({ field: 'day', text: wrongDay });
      dayInput.current?.focus();
      return;
    }
    const entry: NewTimeEntry = { minutes, note: draft.note, billable: draft.billable, ...(draft.day && draft.day !== today ? { executed_at: noonOf(draft.day, timezone) } : {}) };
    setProblem(undefined);
    setSaving(true);
    const billable = draft.billable;
    const keys = presses.get(conversationId) ?? new Map<string, string>();
    presses.set(conversationId, keys);
    const sent = createHeld(keys, entry, (body, key) => timeApi.log(conversationId, body, key)).then((made) => {
      // Done with even if its form is gone by now.
      drafts.delete(conversationId);
      lastBillable = billable;
      return made;
    }, async (error: unknown) => {
      // It may be stored all the same: read before anyone is told, and before it can be sent again.
      if (!isRefusal(error)) await onUnconfirmed();
      throw error;
    }).finally(() => sending.delete(conversationId));
    sending.set(conversationId, sent);
    follow(sent);
  };
  const follow = (sent: Promise<TimeEntry>) => sent.then((made) => {
    reset();
    setSaving(false);
    onLogged(made);
  }, (error: unknown) => {
    setSaving(false);
    setProblem({ field: 'save', text: isRefusal(error) ? refusalOf(error, m.notLogged) : m.unconfirmed });
    onFailed(!isRefusal(error));
  });
  // Opened again while a save runs: this form takes its answer.
  useEffect(() => {
    const running = conversationId ? sending.get(conversationId) : undefined;
    if (running) void follow(running);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const read = checkDuration(draft.time).minutes;
  const day = picked || draft.day !== undefined
    ? <><label className="sr-only" htmlFor={dayId}>{m.dateWorked}</label>
      <input id={dayId} ref={drawnDay} type="date" value={draft.day ?? today} min={firstDay} max={today} disabled={saving}
        aria-invalid={problem?.field === 'day' || undefined} aria-describedby={problem?.field === 'day' ? dayErrorId : undefined}
        onChange={(event) => change({ day: event.target.value })} /></>
    : <button type="button" className="link-button" aria-label={m.changeToday} disabled={saving} onClick={() => { focusDay.current = true; setPicked(true); }}>{m.today}</button>;
  return <form noValidate onSubmit={(event) => { event.preventDefault(); submit(); }}
    // With a draft, Escape drops it and the details stay open; with none, the key is theirs.
    onKeyDown={onEscape(Boolean(draft.time), cancel)}>
    <DurationRow inputRef={input} value={draft.time} onChange={(time) => change({ time })} problem={problem} errorId={errorId} hintId={hintId}
      disabled={!conversationId || saving} placeholder={focused && !draft.time ? m.example : m.logTime} onFocus={() => setFocused(true)} onBlur={() => setFocused(false)} />
    <span className="sr-only" id={hintId}>{m.hint}</span>
    {problem?.field === 'time' && <p id={errorId} role="alert" className="error-copy property-error">{problem.text}</p>}
    {draft.time !== '' && <TimeMore note={draft.note} billable={draft.billable} onNote={(note) => change({ note })} onBillable={(billable) => change({ billable })}
      disabled={saving} day={day} problem={problem} dayErrorId={dayErrorId} onCancel={cancel}
      submit={saving ? m.logging : read === undefined ? m.logTime : m.log(formatMinutes(read))} />}
  </form>;
}
