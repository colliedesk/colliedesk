import { useEffect, useId, useRef } from 'react';
import type { FormEvent, ReactNode } from 'react';
import { dialogKeys, keepDialogFocus, useReturnFocus } from './dialog-keys';
import { XIcon } from './icons';
import './controls.css';

// Dialog is the frame of a form dialog: it holds the focus from the start, Escape closes, Tab stays inside, focus returns to what opened it.
// alert makes it an alertdialog without a close button (a confirmation).
export function Dialog({ title, titleTip, help, onClose, children, footer, onSubmit, alert, closeLabel, className = '' }: {
  title: string; titleTip?: ReactNode; help?: string; onClose: () => void; children: ReactNode; footer: ReactNode; onSubmit?: (event: FormEvent) => void; alert?: boolean;
  closeLabel: string; className?: string;
}) {
  useReturnFocus();
  const root = useRef<HTMLFormElement>(null);
  const titleId = useId();
  // Escape and Tab are heard only from inside, so a dialog where nothing asked for the focus (autoFocus) takes it itself.
  // Not its first field: a phone would open its keyboard over the dialog.
  useEffect(() => { if (!root.current?.contains(document.activeElement)) root.current?.focus(); }, []);
  return (
    <div className="dialog-backdrop" onMouseDown={keepDialogFocus}>
      <form className={`dialog form-dialog ${className}`.trim()} role={alert ? 'alertdialog' : 'dialog'} aria-modal="true" aria-labelledby={titleId} tabIndex={-1} ref={root}
        onKeyDown={dialogKeys(root, onClose)} onSubmit={(event) => { event.preventDefault(); onSubmit?.(event); }} noValidate>
        <header><div>{titleTip ? <div className="heading-with-tip"><h2 id={titleId}>{title}</h2>{titleTip}</div> : <h2 id={titleId}>{title}</h2>}{help && <p>{help}</p>}</div>
          {!alert && <button type="button" className="icon-button" aria-label={closeLabel} onClick={onClose}><XIcon /></button>}</header>
        <div className="form-dialog-body">{children}</div>
        <footer className="button-row form-dialog-footer">{footer}</footer>
      </form>
    </div>
  );
}

// Field is a labelled control with its refusal and help tied to it (aria-describedby).
// announce says a refusal aloud as it appears (role="alert").
export function Field({ label, error, help, children, id, announce }: { label: string; error?: string; help?: string; announce?: boolean; children: (props: { id: string; 'aria-invalid'?: true; 'aria-describedby'?: string }) => ReactNode; id: string }) {
  const note = `${id}-note`;
  const hint = `${id}-help`;
  // The refusal comes first; the field's own help stays under it, since it often says how to fix it.
  const described = [error && note, help && hint].filter(Boolean).join(' ');
  return <div className={`field${error ? ' field-bad' : ''}`}><label className="field-label" htmlFor={id}>{label}</label>
    {children({ id, ...(error ? { 'aria-invalid': true } : {}), ...(described ? { 'aria-describedby': described } : {}) })}
    {error && <span className="error-copy field-note" id={note} role={announce ? 'alert' : undefined}>{error}</span>}
    {help && <span className="help field-note" id={hint}>{help}</span>}
  </div>;
}
