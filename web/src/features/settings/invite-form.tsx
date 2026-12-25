import { useId, useRef, useState } from 'react';
import type { FormEvent, KeyboardEvent } from 'react';
import type { InviteDelivery } from '../../api/invites';
import type { Role } from '../../api/schemas';
import { ChevronDownIcon } from '../../ui/icons';
import { RoleCheckboxes } from './role-checkboxes';
import { roleMessages } from './roles-messages';
import { invitesMessages as m } from './invites-messages';
import { parseEmails } from './parse-emails';
import type { TypedAddress } from './parse-emails';

// One press invites at most this many; the rest stay in the box (the server takes 50).
export const inviteBatchSize = 50;

export interface InviteFormProps {
  text: string;
  onText: (text: string) => void;
  roles: Role[];
  chosen: string[];
  onRoles: (roleIds: string[]) => void;
  // canEmail false is a server that cannot send: the only press makes links.
  canEmail: boolean;
  seatsLeft: number | null;
  // noSeatsId is the id of the no-seats line, which the form draws, so a button elsewhere can say why it is off.
  noSeatsId?: string;
  // canRevoke and billingLink decide what the no-seats line suggests.
  canRevoke: boolean;
  billingLink: boolean;
  // sending is the press now on its way, if one is.
  sending?: InviteDelivery;
  failure?: string;
  onSend: (delivery: InviteDelivery, entries: TypedAddress[]) => void;
}

// NoSeats is the line said when no seat is left, with what the person can do about it.
export function NoSeats({ billingLink, canRevoke }: { billingLink: boolean; canRevoke: boolean }) {
  return <><b>{m.noSeats}</b>{' '}{billingLink && canRevoke ? <>{m.noSeatsRest}{' '}<a href="/settings/billing">{m.changePlanInline}</a>.</> : m.noSeatsAdmin}</>;
}

export function InviteForm({ text, onText, roles, chosen, onRoles, canEmail, seatsLeft, noSeatsId, canRevoke, billingLink, sending, failure, onSend }: InviteFormProps) {
  const id = useId();
  const box = useRef<HTMLTextAreaElement>(null);
  const rolesButton = useRef<HTMLButtonElement>(null);
  const [picking, setPicking] = useState(false);
  const [empty, setEmpty] = useState(false);
  const entries = parseEmails(text);
  const people = entries.filter((entry) => entry.email).length;
  const noSeats = seatsLeft === 0;
  const over = entries.length - inviteBatchSize;
  const off = sending !== undefined || chosen.length === 0 || noSeats;
  const submit = (delivery: InviteDelivery) => {
    if (off) return;
    if (entries.length === 0) { setEmpty(true); box.current?.focus(); return; }
    onSend(delivery, entries);
  };
  const press = (event: FormEvent) => { event.preventDefault(); submit(canEmail ? 'email' : 'link'); };
  // Enter is a new line; Ctrl or Cmd with it sends.
  const keys = (event: KeyboardEvent) => {
    if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) { event.preventDefault(); submit(canEmail ? 'email' : 'link'); }
  };
  const label = sending ? (sending === 'link' ? m.makingLinks : m.sending) : over > 0 ? (canEmail ? m.sendFirst : m.makeFirst) : canEmail ? m.send(people) : m.makeLinks(people);
  const warning = noSeats ? <NoSeats billingLink={billingLink} canRevoke={canRevoke} />
    : over > 0 ? <><b>{m.overFifty}</b>{' '}{m.overFiftyRest(over)}</>
      : seatsLeft !== null && people > seatsLeft ? <><b>{m.fewSeats(seatsLeft)}</b>{' '}{m.fewSeatsRest}{billingLink && <>{' '}<a href="/settings/billing">{m.changePlan}</a></>}</>
        : undefined;
  const count = [people > 0 ? m.people(people) : '', seatsLeft !== null ? m.seats(seatsLeft) : ''].filter(Boolean).join(' · ');
  const warningId = noSeats && noSeatsId ? noSeatsId : `${id}-warning`;
  const described = [`${id}-help`, `${id}-count`, warning ? warningId : '', empty ? `${id}-empty` : ''].filter(Boolean).join(' ');
  return (
    // Esc closes the picker from the Roles button as well as from inside it, and keeps the focus on the button.
    <form className="inv-form settings-row" noValidate onSubmit={press}
      onKeyDown={(event) => { if (event.key === 'Escape' && picking) { setPicking(false); rolesButton.current?.focus(); } }}>
      {!canEmail && <p className="notice" data-quiet="state"><span>{m.noMail}</span>{' '}
        <a href={m.setUpEmailHref} target="_blank" rel="noreferrer">{m.setUpEmail}<span className="sr-only"> {m.newTab}</span></a></p>}
      <div className={empty ? 'field field-bad' : 'field'}>
        <label className="field-label" htmlFor={`${id}-box`}>{m.emails}</label>
        <textarea ref={box} id={`${id}-box`} className="inv-box" rows={3} autoComplete="off" autoCapitalize="none" spellCheck={false}
          placeholder={m.emailsPlaceholder} aria-describedby={described} aria-invalid={empty || undefined} readOnly={sending !== undefined}
          value={text} onKeyDown={keys} onChange={(event) => { setEmpty(false); onText(event.target.value); }} />
        {empty && <p className="error-copy field-note" id={`${id}-empty`} role="alert">{m.typeSomething}</p>}
        <div className="inv-under"><span className="help" id={`${id}-help`}>{m.emailsHelp}</span><span className="inv-count" id={`${id}-count`}>{count}</span></div>
      </div>
      {warning && <p className="warning-note" id={warningId}>{warning}</p>}
      <div className="inv-actions">
        <div className="inv-roles"><span id={`${id}-roles-label`}>{m.roles}</span>
          <button ref={rolesButton} type="button" aria-expanded={picking} aria-controls="invite-roles" aria-labelledby={`${id}-roles-label ${id}-roles-value`} onClick={() => setPicking((open) => !open)}>
            <span id={`${id}-roles-value`}>{roleMessages.invitesRoles(roles.filter((role) => chosen.includes(role.id)).map((role) => role.name))}</span><ChevronDownIcon /></button></div>
        <button type="submit" className="primary-action" aria-disabled={off || undefined} aria-describedby={noSeats ? warningId : undefined}>{label}</button>
        {canEmail && <button type="button" className="link-button" aria-disabled={off || undefined} aria-describedby={noSeats ? warningId : undefined} onClick={() => submit('link')}>{m.linksInstead}</button>}
      </div>
      {picking && <div id="invite-roles" className="invite-roles">
        <RoleCheckboxes idPrefix="invite-role" roles={roles} chosen={chosen} onChange={onRoles} />
        {chosen.length === 0 && <p className="error-copy" role="alert">{roleMessages.atLeastOne}</p>}
      </div>}
      {failure && <p role="alert" className="error-copy">{failure}</p>}
    </form>
  );
}
