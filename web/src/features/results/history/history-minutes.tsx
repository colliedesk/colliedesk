import { useRef, useState } from 'react';
import type { FormEvent, ReactNode } from 'react';
import type { ResultsHistory } from '../../../api/results-history';
import { CountLink } from './history-links';
import { historyMessages as m, n } from './history-messages';
import { useHistoryUpdate } from './use-history-update';

// A decimal with a point or a comma, as people type it.
const decimal = /^\d+([.,]\d+)?$/;
const parse = (text: string) => {
  const value = decimal.test(text.trim()) ? Number(text.trim().replace(',', '.')) : Number.NaN;
  return value >= 0.1 && value <= 480 ? Math.round(value * 10) / 10 : undefined;
};

// HistoryMinutes is the minutes a reply takes, which the hours rest on: measured from the time entries or typed
// by the team. ask opens the field when there is no number and the history can use one.
export function HistoryMinutes({ minutes, ask, canEdit }: { minutes: ResultsHistory['minutes']; ask: boolean; canEdit: boolean }) {
  const update = useHistoryUpdate();
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState('');
  const [invalid, setInvalid] = useState(false);
  const [saved, setSaved] = useState('');
  // Where the focus goes once that control is on screen.
  const focusNext = useRef<'field' | 'change' | undefined>(undefined);
  const field = (node: HTMLInputElement | null) => {
    if (!node || focusNext.current !== 'field') return;
    focusNext.current = undefined;
    node.focus();
    node.select();
  };
  const change = (node: HTMLButtonElement | null) => {
    if (!node || focusNext.current !== 'change') return;
    focusNext.current = undefined;
    node.focus();
  };
  const save = (value: number | null) => update.mutate({ minutes_per_reply: value }, {
    onSuccess: (history) => {
      focusNext.current = history.minutes.value === null ? 'field' : 'change';
      setEditing(false);
      setText('');
      setSaved(history.hours_a_month ? m.minutes.savedHours(history.hours_a_month) : m.minutes.saved);
    },
  });
  const close = () => {
    focusNext.current = 'change';
    setEditing(false);
    setInvalid(false);
    update.reset();
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    const value = parse(text);
    setInvalid(value === undefined);
    setSaved('');
    if (value !== undefined) save(value);
  };
  const failed = update.isError ? m.minutes.failed : undefined;
  const error = invalid ? m.minutes.invalid : failed;
  const { value } = minutes;
  let body: ReactNode = null;
  if (editing || (value === null && ask)) {
    body = canEdit ? <form className="history-form" noValidate onSubmit={submit} onKeyDown={(event) => { if (editing && event.key === 'Escape') close(); }}>
      <label htmlFor="history-minutes">{m.minutes.label}</label>
      <div className="history-form-row">
        <input id="history-minutes" ref={field} inputMode="decimal" autoComplete="off" value={text} aria-invalid={error ? true : undefined} aria-describedby={error ? 'minutes-error' : undefined}
          onChange={(event) => { setText(event.target.value); setInvalid(false); }} />
        <button type="submit" disabled={update.isPending}>{update.isPending ? m.minutes.saving : m.minutes.save}</button>
        {editing && <button type="button" className="link-button" onClick={close}>{m.minutes.cancel}</button>}
      </div>
      {error && <span className="error-copy" id="minutes-error" role="alert">{error}</span>}
    </form> : <p>{m.minutes.adminAdds}</p>;
  } else if (value !== null) {
    const typed = minutes.from === 'typed';
    body = <>
      <p className="history-minutes">
        <span><strong>{m.minutes.perReply(value)}</strong>{typed ? m.minutes.typed : minutes.sample && <>{m.minutes.median}
          <CountLink result={minutes.sample.result}>{m.rows.ticketCount(minutes.sample.count)}</CountLink>{m.minutes.withEntries}</>}</span>
        {canEdit && <button type="button" ref={change} className="link-button" onClick={() => { focusNext.current = 'field'; setText(n(value)); setSaved(''); setEditing(true); update.reset(); }}>{m.minutes.change}</button>}
        {canEdit && typed && <button type="button" className="link-button" disabled={update.isPending} onClick={() => save(null)}>
          {minutes.measured === null ? m.minutes.remove : m.minutes.useMeasured(minutes.measured)}</button>}
      </p>
      {failed && <p role="alert" className="error-copy">{failed}</p>}
    </>;
  }
  return <>{body}<p role="status" className="sr-only">{saved}</p></>;
}
