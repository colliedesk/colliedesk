import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { nameMessages } from './name-messages';

// PersonName is what a form sends: a last name left empty is not sent.
export interface PersonName { first_name: string; last_name?: string }

// The server allows this many characters after trimming.
const nameMaxLength = 80;

// useNameFields draws First name and Last name side by side, for sign-up, an invite and the question asked once.
// read gives the trimmed names, or says that the first name is missing, puts the focus there and gives nothing.
// known is a name to start from. autoFocus puts the focus in First name, except where that would open a keyboard over
// the page (a touch screen).
export function useNameFields({ known, autoFocus = false }: { known?: { first: string; last: string }; autoFocus?: boolean } = {}): { fields: ReactNode; read: () => PersonName | undefined } {
  const [first, setFirst] = useState(known?.first.slice(0, nameMaxLength) ?? '');
  const [last, setLast] = useState(known?.last.slice(0, nameMaxLength) ?? '');
  const [missing, setMissing] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const line = useId();
  useEffect(() => { if (autoFocus && !window.matchMedia?.('(pointer: coarse)').matches) input.current?.focus(); }, [autoFocus]);
  const read = () => {
    const first_name = first.trim();
    const last_name = last.trim();
    if (!first_name) {
      setMissing(true);
      input.current?.focus();
      return undefined;
    }
    return { first_name, ...(last_name ? { last_name } : {}) };
  };
  const fields = <div className="name-fields">
    <div className="name-row">
      <label className="field"><span>{nameMessages.firstName}</span>
        <input ref={input} value={first} required maxLength={nameMaxLength} autoComplete="given-name" aria-invalid={missing || undefined} aria-describedby={line}
          onChange={(event) => { setMissing(false); setFirst(event.target.value); }} /></label>
      <label className="field"><span>{nameMessages.lastName}</span>
        <input value={last} maxLength={nameMaxLength} autoComplete="family-name" onChange={(event) => setLast(event.target.value)} /></label>
    </div>
    <p id={line} className="name-line" data-missing={missing || undefined}>{missing ? nameMessages.firstNameMissing : nameMessages.firstNameUse}</p>
  </div>;
  return { fields, read };
}
