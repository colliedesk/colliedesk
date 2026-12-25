import { useEffect, useId, useRef, useState } from 'react';
import type { KeyboardEvent, ReactNode } from 'react';
import type { ConversationField, FieldValue } from '../../../api/conversation-fields';
import { CheckIcon, ChevronDownIcon } from '../../../ui/icons';
import { fieldMessages as m, numberOf, plain } from './field-messages';
import { editOf, flightOf, setEdit } from './field-store';
import type { Edit } from './field-store';

// Past this many options a dropdown is a menu with a search, not a select.
export const manyOptions = 20;

// What leaving the field sends: nothing when it is as saved (or on its way), or when it is no value at all.
export function commitEdit(conversationId: string, value: FieldValue, save: (text: string) => void) {
  const { field } = value;
  const now = editOf(conversationId, field.id);
  if (!now || now.saving || now.failed) return;
  // Half a date is nothing: the saved day comes back. A wrong number stays, with what is wrong under it.
  if (now.bad && field.type === 'date') { setEdit(conversationId, field.id); return; }
  const next = field.type === 'number' ? numberOf(now.text) : field.type === 'text' ? now.text.trim() : now.text;
  if (next === undefined) { setEdit(conversationId, field.id, { ...now, bad: true }); return; }
  // While a save is on its way, the field will hold what that one carries, not what was saved before it.
  const flight = flightOf(conversationId, field.id);
  if (flight ? next === flight.text : next === savedOf(value)) {
    setEdit(conversationId, field.id, flight && { text: flight.text, saving: flight.done } satisfies Edit);
    return;
  }
  save(next);
}
const savedOf = (value: FieldValue) => (value.field.type === 'dropdown' ? value.option_id : value.value) ?? '';

// Label above the value: a long name or saved value, and a number too long for the narrow column, which would be cut.
export const longNumber = ({ field, value }: FieldValue) => field.type === 'number' && (value ?? '').length > 11;
export const stacked = (item: FieldValue) => item.field.name.length > 24 || (item.value ?? '').length > 40 || (item.value ?? '').includes('\n') || longNumber(item);

export interface FieldRowProps {
  value: FieldValue;
  definition?: ConversationField;
  conversationId: string;
  controlId: string;
  // The line under a field the resolve waits for.
  missing?: string;
  save: (text: string) => void;
}

// One field a person can change: a value at rest, saved when the field is left (or a choice is made).
export function FieldRow({ value, definition, conversationId, controlId, missing, save }: FieldRowProps) {
  const { field } = value;
  const errorId = useId();
  const saved = savedOf(value);
  const edit = editOf(conversationId, field.id);
  const dropdown = field.type === 'dropdown';
  const text = edit && !(dropdown && edit.failed) ? edit.text : saved;
  const badNumber = field.type === 'number' && Boolean(edit?.bad);
  const empty = field.required_on_close ? m.needed : m.none;
  const type = (next: string, bad?: boolean) => setEdit(conversationId, field.id, { text: next, ...(bad ? { bad } : {}) });
  const commit = () => commitEdit(conversationId, value, save);
  // Escape takes back what was typed and nothing else: the drawer stays open.
  const escape = (event: KeyboardEvent) => {
    const now = editOf(conversationId, field.id);
    if (event.key !== 'Escape' || !now || now.saving) return false;
    event.preventDefault();
    event.stopPropagation();
    setEdit(conversationId, field.id);
    return true;
  };
  const keys = (event: KeyboardEvent) => {
    if (escape(event) || event.key !== 'Enter' || event.nativeEvent.isComposing) return;
    // A phone's keyboard has no Shift+Enter: there Enter is a new line in a text, and leaving the field saves.
    if (field.type === 'text' && (event.shiftKey || window.matchMedia?.('(pointer: coarse)').matches)) return;
    event.preventDefault();
    commit();
  };
  const under: ReactNode = edit?.failed ? <>{dropdown ? m.notSavedPick : m.notSaved}
      {!dropdown && <> <button type="button" className="link-button" onClick={() => save(edit.text)}>{m.tryAgain}</button></>}</>
    : badNumber ? m.numberFormat : missing;
  const invalid = Boolean(under);
  const described = invalid ? errorId : undefined;
  const aria = { 'aria-required': field.required_on_close || undefined, 'aria-invalid': invalid || undefined, 'aria-describedby': described };
  const stack = stacked(value);
  const options = definition?.options ?? [];
  // An archived option stays listed while it is the one chosen.
  const offered = options.filter((option) => !option.archived || option.id === saved);
  const listed = saved && !offered.some((option) => option.id === saved) ? [...offered, { id: saved, label: value.value ?? '', archived: false }] : offered;
  const labelOf = (option: { label: string; archived: boolean }) => (option.archived ? m.optionArchived(option.label) : option.label);
  const choose = (next: string) => {
    if (next === text && !edit?.failed) return;
    save(next);
  };
  const long = dropdown && options.filter((option) => !option.archived).length > manyOptions;
  return <div className="cf-row" data-stack={stack || undefined} style={long ? { position: 'relative' } : undefined}>
    <label htmlFor={controlId}>{field.name}</label>
    {field.type === 'number' ? <input id={controlId} inputMode="decimal" autoComplete="off" placeholder={empty} value={text} title={longNumber(value) ? saved : undefined} {...aria}
      onChange={(event) => type(event.target.value)} onBlur={commit} onKeyDown={keys} />
      : field.type === 'date' ? <span className="cf-date" data-empty={!text || undefined}>
        <input id={controlId} type="date" value={text} {...aria} onKeyDown={keys}
          onChange={(event) => { type(event.target.value, event.target.validity.badInput); if (event.target.value >= '1000') commit(); }}
          onBlur={commit} />
        <span aria-hidden="true">{text ? '' : empty}</span></span>
      : long ? <Pick id={controlId} name={field.name} empty={empty} text={text} options={listed.map((option) => ({ id: option.id, label: labelOf(option) }))} choose={choose} aria={aria} />
      : dropdown ? <select id={controlId} value={text} data-empty={!text || undefined} title={listed.find((option) => option.id === text)?.label} {...aria}
        onChange={(event) => choose(event.target.value)}>
        <option value="">{empty}</option>
        {listed.map((option) => <option key={option.id} value={option.id}>{labelOf(option)}</option>)}
      </select>
      : <AutoText id={controlId} empty={empty} text={text} aria={aria} onChange={type} onBlur={commit} onKeyDown={keys} />}
    {under && <p className={`cf-under${invalid ? ' error-copy' : ''}`} id={errorId} role="alert">{under}</p>}
  </div>;
}

type Aria = { 'aria-required'?: true; 'aria-invalid'?: true; 'aria-describedby'?: string };

// The text grows with its lines; where the browser cannot size a field by its content, the height is measured.
function AutoText({ id, empty, text, aria, onChange, onBlur, onKeyDown }: {
  id: string; empty: string; text: string; aria: Aria; onChange: (text: string) => void; onBlur: () => void; onKeyDown: (event: KeyboardEvent) => void;
}) {
  const area = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    const node = area.current;
    if (!node || globalThis.CSS?.supports?.('field-sizing', 'content')) return;
    node.style.height = 'auto';
    if (node.scrollHeight) node.style.height = `${node.scrollHeight}px`;
  }, [text]);
  return <textarea ref={area} id={id} rows={1} maxLength={10000} placeholder={empty} value={text} {...aria}
    onChange={(event) => onChange(event.target.value)} onBlur={onBlur} onKeyDown={onKeyDown} />;
}

// A dropdown of more than 20 options: the value opens a menu with a search over the list.
function Pick({ id, name, empty, text, options, choose, aria }: {
  id: string; name: string; empty: string; text: string; options: { id: string; label: string }[]; choose: (id: string) => void; aria: Aria;
}) {
  const menu = useRef<HTMLDetailsElement>(null);
  const [find, setFind] = useState('');
  const shown = options.find((option) => option.id === text)?.label ?? empty;
  const matches = find ? options.filter((option) => plain(option.label).includes(plain(find))) : options;
  const items = () => [...(menu.current?.querySelectorAll<HTMLButtonElement>('.cf-options button') ?? [])];
  const close = (focus: boolean) => {
    if (!menu.current) return;
    menu.current.open = false;
    setFind('');
    if (focus) menu.current.querySelector('summary')?.focus();
  };
  const pick = (value: string) => { close(true); choose(value); };
  const move = (event: KeyboardEvent) => {
    if (event.key === 'Escape' && menu.current?.open) { event.stopPropagation(); close(true); return; }
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
    event.preventDefault();
    const list = items();
    const at = list.indexOf(document.activeElement as HTMLButtonElement);
    list[Math.max(0, Math.min(list.length - 1, at + (event.key === 'ArrowDown' ? 1 : -1)))]?.focus();
  };
  return <details ref={menu} className="action-menu property-menu cf-pick" data-empty={!text || undefined} onKeyDown={move}
    onToggle={() => { if (menu.current?.open) menu.current.querySelector<HTMLInputElement>('.cf-find')?.focus(); else setFind(''); }}
    onBlur={(event) => { if (!menu.current?.contains(event.relatedTarget as Node | null)) close(false); }}>
    <summary id={id} aria-label={`${name}: ${shown}`} {...aria}><span>{shown}</span><ChevronDownIcon /></summary>
    {/* The popover takes the focus Safari does not give a pressed button, so a press in it does not close the menu. */}
    <div className="action-popover" role="group" aria-label={name} tabIndex={-1}>
      <input className="cf-find" type="search" aria-label={m.findOption} placeholder={m.findOption} value={find} onChange={(event) => setFind(event.target.value)}
        onKeyDown={(event) => { if (event.key === 'Enter' && !event.nativeEvent.isComposing) { event.preventDefault(); const first = matches[0]; if (first) pick(first.id); } }} />
      <ul className="cf-options">
        {!find && <li><button type="button" data-none aria-pressed={!text} onClick={() => pick('')}>{empty}{!text && <CheckIcon />}</button></li>}
        {matches.map((option) => <li key={option.id}><button type="button" aria-pressed={option.id === text} onClick={() => pick(option.id)}>{option.label}{option.id === text && <CheckIcon />}</button></li>)}
        {matches.length === 0 && <li><p>{m.noOption}</p></li>}
      </ul>
    </div>
  </details>;
}
