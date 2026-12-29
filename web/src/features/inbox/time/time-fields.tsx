import { useId } from 'react';
import type { KeyboardEvent, ReactNode, Ref } from 'react';
import { composing } from '../../../lib/typing-target';
import { ClockIcon } from '../../../ui/icons';
import { timeMessages as m } from './time-messages';

// The fields a new entry and an edited one share, with the same keys and the same errors.

export type FieldProblem = { field: 'time' | 'day' | 'save'; text: string };

interface DurationProps {
  value: string;
  onChange: (value: string) => void;
  problem?: FieldProblem;
  errorId: string;
  hintId?: string;
  disabled?: boolean;
  placeholder?: string;
  inputRef?: Ref<HTMLInputElement>;
  onFocus?: () => void;
  onBlur?: () => void;
}

// onEscape runs cancel for an Escape in a form, and keeps it from the details around it. An input method's Escape
// only drops what it is composing.
export const onEscape = (active: boolean, cancel: () => void) => (event: KeyboardEvent) => {
  if (event.key !== 'Escape') return;
  if (composing(event.nativeEvent)) { event.stopPropagation(); return; }
  if (!active) return;
  event.preventDefault();
  event.stopPropagation();
  cancel();
};

export function DurationRow({ value, onChange, problem, errorId, hintId, disabled, placeholder, inputRef, onFocus, onBlur }: DurationProps) {
  const invalid = problem?.field === 'time';
  return <label className="property-row time-row"><span>{m.time}</span>
    <input ref={inputRef} inputMode="text" autoComplete="off" enterKeyHint="done" placeholder={placeholder} value={value} disabled={disabled}
      data-draft={value ? true : undefined} aria-invalid={invalid || undefined} aria-describedby={invalid ? errorId : hintId}
      onChange={(event) => onChange(event.target.value)} onFocus={onFocus} onBlur={onBlur}
      // An input method's Enter picks a character; it must not log.
      onKeyDown={(event) => { if (event.key === 'Enter' && composing(event.nativeEvent)) event.preventDefault(); }} />
    <ClockIcon />
  </label>;
}

// Enter in the note is a new line, as in the reply box; Ctrl or ⌘ with it saves.
function noteKeys(event: KeyboardEvent<HTMLTextAreaElement>) {
  if (event.key !== 'Enter' || !(event.ctrlKey || event.metaKey) || composing(event.nativeEvent)) return;
  event.preventDefault();
  event.currentTarget.form?.requestSubmit();
}

interface MoreProps {
  note: string;
  billable: boolean;
  onNote: (note: string) => void;
  onBillable: (billable: boolean) => void;
  disabled: boolean;
  // The date control beside Billable, where the form has no date row of its own.
  day?: ReactNode;
  problem?: FieldProblem;
  dayErrorId: string;
  submit: string;
  onCancel: () => void;
}

export function TimeMore({ note, billable, onNote, onBillable, disabled, day, problem, dayErrorId, submit, onCancel }: MoreProps) {
  const noteId = useId();
  return <div className="time-more">
    <div className="field"><label className="field-label" htmlFor={noteId}>{m.note}</label>
      <textarea id={noteId} rows={2} maxLength={2000} value={note} disabled={disabled} onChange={(event) => onNote(event.target.value)} onKeyDown={noteKeys} /></div>
    <div className="time-options">
      <label className="field-inline"><input type="checkbox" checked={billable} disabled={disabled} onChange={(event) => onBillable(event.target.checked)} /><span>{m.billable}</span></label>
      {day}
    </div>
    {problem?.field === 'day' && <p id={dayErrorId} role="alert" className="error-copy">{problem.text}</p>}
    {problem?.field === 'save' && <p role="alert" className="error-copy">{problem.text}</p>}
    <div className="button-row"><button type="submit" disabled={disabled}>{submit}</button><button type="button" className="ghost" disabled={disabled} onClick={onCancel}>{m.cancel}</button></div>
  </div>;
}
