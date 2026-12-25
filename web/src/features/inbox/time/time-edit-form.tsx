import { useEffect, useId, useRef, useState } from 'react';
import { formatMinutes } from '../../../lib/format-minutes';
import { zonedDay } from '../../../lib/zoned-day';
import { timeApi } from './time-api';
import type { TimeEntry, TimeEntryChanges } from './time-api';
import { DurationRow, TimeMore, onEscape } from './time-fields';
import type { FieldProblem } from './time-fields';
import { timeMessages as m } from './time-messages';
import { checkDuration, dayProblem, firstDay, noonOf, refusalOf } from './time-rules';

interface EditTimeFormProps {
  entry: TimeEntry;
  // The form's name: which entry it edits.
  label: string;
  today: string;
  timezone: string;
  onSaved: (entry: TimeEntry) => void;
  onSaving: (saving: boolean) => void;
  onCancel: () => void;
}

export function EditTimeForm({ entry, label, today, timezone, onSaved, onSaving, onCancel }: EditTimeFormProps) {
  const before = zonedDay(entry.executed_at, timezone);
  const [time, setTime] = useState(() => formatMinutes(entry.minutes));
  const [note, setNote] = useState(entry.note);
  const [billable, setBillable] = useState(entry.billable);
  const [day, setDay] = useState(before);
  const [problem, setProblem] = useState<FieldProblem>();
  const [saving, setSaving] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const errorId = useId();
  const dayErrorId = useId();
  useEffect(() => {
    input.current?.focus();
    input.current?.select();
  }, []);

  const submit = async () => {
    if (saving) return;
    const { minutes, problem: wrong } = checkDuration(time);
    if (wrong !== undefined) {
      setProblem({ field: 'time', text: wrong });
      input.current?.focus();
      return;
    }
    // An entry's own day is kept as it is; only a day picked now is checked and sent.
    const moved = day !== before;
    const wrongDay = moved ? dayProblem(day, today) : undefined;
    if (wrongDay) {
      setProblem({ field: 'day', text: wrongDay });
      return;
    }
    const changes: TimeEntryChanges = {
      ...(minutes !== entry.minutes ? { minutes } : {}), ...(note !== entry.note ? { note } : {}),
      ...(billable !== entry.billable ? { billable } : {}), ...(moved ? { executed_at: noonOf(day, timezone) } : {}),
    };
    if (Object.keys(changes).length === 0) {
      onCancel();
      return;
    }
    setProblem(undefined);
    setSaving(true);
    onSaving(true);
    try {
      onSaved(await timeApi.update(entry.conversation_id, entry.id, changes));
      onSaving(false);
    } catch (error) {
      onSaving(false);
      setSaving(false);
      setProblem({ field: 'save', text: refusalOf(error, m.notSaved) });
    }
  };

  return <form noValidate aria-label={label} onSubmit={(event) => { event.preventDefault(); void submit(); }}
    onKeyDown={onEscape(true, onCancel)}>
    <DurationRow inputRef={input} value={time} onChange={(value) => { setTime(value); setProblem(undefined); }} problem={problem} errorId={errorId} disabled={saving} />
    {problem?.field === 'time' && <p id={errorId} role="alert" className="error-copy property-error">{problem.text}</p>}
    <label className="property-row time-date"><span>{m.date}</span>
      <input type="date" value={day} min={firstDay} max={today} disabled={saving} aria-invalid={problem?.field === 'day' || undefined}
        aria-describedby={problem?.field === 'day' ? dayErrorId : undefined} onChange={(event) => { setDay(event.target.value); setProblem(undefined); }} /></label>
    <TimeMore note={note} billable={billable} onNote={setNote} onBillable={setBillable} disabled={saving} problem={problem} dayErrorId={dayErrorId}
      submit={saving ? m.saving : m.save} onCancel={onCancel} />
  </form>;
}
