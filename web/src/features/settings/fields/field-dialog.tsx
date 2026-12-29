import { useEffect, useId, useRef, useState } from 'react';
import type { ClipboardEvent, KeyboardEvent } from 'react';
import type { ConversationField, FieldChange, FieldType, NewField } from '../../../api/conversation-fields';
import { ConflictError, InvalidRequestError } from '../../../api/client';
import { Dialog, Field } from '../../../ui/dialog';
import { HelpTip } from '../../../ui/help-tip';
import { RowMenu } from '../row-menu';
import { fieldsSettingsMessages as m } from './messages';

const types: FieldType[] = ['text', 'dropdown', 'number', 'date'];
// The most options of a list, past which a search is offered, and how many are drawn before Show all.
const most = 1000;
const searchPast = 20;
const drawn = 50;

interface Option { key: number; id?: string; label: string; archived: boolean }

export interface FieldDialogProps {
  // The field being edited; none adds one.
  field?: ConversationField;
  // The names in use, so a taken one is said before the save.
  names: string[];
  onClose: () => void;
  onCreate: (value: NewField) => Promise<unknown>;
  onChange: (value: FieldChange) => Promise<unknown>;
  // Reads the field again after someone else changed it; the dialog then opens on what is stored.
  onReload: () => void;
}

// FieldDialog adds or edits one field: its name, its type (when new), whether a resolve waits for it, and the options
// of a list.
export function FieldDialog({ field, names, onClose, onCreate, onChange, onReload }: FieldDialogProps) {
  const id = useId();
  const next = useRef(0);
  const option = (label: string, saved?: { id: string; archived: boolean }): Option => ({ key: next.current++, id: saved?.id, label, archived: saved?.archived ?? false });
  const [name, setName] = useState(field?.name ?? '');
  const [type, setType] = useState<FieldType>(field?.type ?? 'text');
  const [needed, setNeeded] = useState(field?.required_on_close ?? false);
  const [options, setOptions] = useState<Option[]>(() => (field?.options.length ? field.options.map((item) => option(item.label, item)) : [option('')]));
  const [problem, setProblem] = useState<{ name?: string; options?: string; at?: number; form?: string }>({});
  const [conflict, setConflict] = useState(false);
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const [find, setFind] = useState('');
  const [all, setAll] = useState(false);
  const [focus, setFocus] = useState<number>();
  const list = useRef<HTMLOListElement>(null);
  const nameBox = useRef<HTMLInputElement>(null);
  const first = useRef(JSON.stringify([name, type, needed, options.map((item) => [item.label, item.archived])]));
  const dirty = first.current !== JSON.stringify([name, type, needed, options.map((item) => [item.label, item.archived])]);
  const kept = options.filter((item) => !item.archived);
  const gone = options.filter((item) => item.archived);
  const matching = find ? kept.filter((item) => item.label.toLowerCase().includes(find.toLowerCase())) : kept;
  const shown = all || find ? matching : matching.slice(0, drawn);
  const stored = new Set(field?.options.map((item) => item.id));
  const change = (key: number, label: string) => setOptions((current) => current.map((item) => (item.key === key ? { ...item, label } : item)));
  // New options go after `after`, or at the end; the last of them takes the focus.
  const insert = (labels: string[], after?: number, replace = false) => {
    const added = labels.map((label) => option(label));
    setOptions((current) => {
      const at = after === undefined ? current.length : current.findIndex((item) => item.key === after) + 1;
      const result = [...current.slice(0, at), ...added, ...current.slice(at)];
      return replace ? result.filter((item) => item.key !== after) : result;
    });
    setAll(true);
    setFind('');
    setFocus(added.at(-1)?.key);
  };
  useEffect(() => {
    if (focus === undefined) return;
    list.current?.querySelector<HTMLInputElement>(`input[data-key="${focus}"]`)?.focus();
    setFocus(undefined);
  }, [focus]);
  const keys = (event: KeyboardEvent<HTMLInputElement>, key: number) => {
    if (event.key !== 'Enter') return;
    // Enter adds the next option; it never sends the form.
    event.preventDefault();
    if (!event.nativeEvent.isComposing) insert([''], key);
  };
  const paste = (event: ClipboardEvent<HTMLInputElement>, item: Option) => {
    const lines = event.clipboardData.getData('text').split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
    if (lines.length < 2) return;
    event.preventDefault();
    insert(lines, item.key, item.label === '');
  };
  const move = (key: number, step: -1 | 1) => setOptions((current) => {
    const inUse = current.filter((item) => !item.archived);
    const at = inUse.findIndex((item) => item.key === key);
    const to = at + step;
    if (to < 0 || to >= inUse.length) return current;
    [inUse[at], inUse[to]] = [inUse[to], inUse[at]];
    return [...inUse, ...current.filter((item) => item.archived)];
  });
  const close = () => { if (dirty && !asking) setAsking(true); else onClose(); };

  const check = (): boolean => {
    const trimmed = name.trim();
    const found: typeof problem = {};
    if (!trimmed) found.name = m.nameRequired;
    else if (names.some((other) => other.toLowerCase() === trimmed.toLowerCase())) found.name = m.nameTaken;
    if (type === 'dropdown') {
      // Saved options may differ by case only (the server keeps them apart); one added or renamed may not.
      const seen: { label: string; typed: boolean }[] = [];
      for (const item of options) {
        const label = item.label.trim();
        const was = field?.options.find((option) => option.id === item.id)?.label;
        if (!label) {
          if (was === undefined) continue;
          found.options = m.cleared(was);
          found.at = item.key;
          break;
        }
        const typed = was !== label;
        if (seen.some((other) => other.label.toLowerCase() === label.toLowerCase() && (typed || other.typed || other.label === label))) { found.options = m.twice(label); found.at = item.key; break; }
        seen.push({ label, typed });
      }
      if (!found.options && !options.some((item) => !item.archived && item.label.trim())) { found.options = m.noOptions; found.at = kept[0]?.key; }
      else if (!found.options && seen.length > most) found.options = m.tooMany;
    }
    setProblem(found);
    if (found.name) nameBox.current?.focus();
    else if (found.options) {
      setAll(true);
      setFind('');
      if (found.at !== undefined) setFocus(found.at);
    }
    return !found.name && !found.options;
  };
  const submit = async () => {
    if (busy || conflict || !check()) return;
    setBusy(true);
    const labels = options.filter((item) => item.label.trim());
    try {
      if (!field) await onCreate({ name: name.trim(), type, required_on_close: needed, ...(type === 'dropdown' ? { options: labels.map((item) => item.label.trim()) } : {}) });
      else {
        const sent = labels.map((item) => ({ ...(item.id ? { id: item.id } : {}), label: item.label.trim(), archived: item.archived }));
        const changes: Omit<FieldChange, 'updated_at'> = {
          ...(name.trim() !== field.name ? { name: name.trim() } : {}),
          ...(needed !== field.required_on_close ? { required_on_close: needed } : {}),
          ...(type === 'dropdown' && JSON.stringify(sent) !== JSON.stringify(field.options.map((item) => ({ id: item.id, label: item.label, archived: item.archived }))) ? { options: sent } : {}),
        };
        if (Object.keys(changes).length > 0) await onChange({ updated_at: field.updated_at, ...changes });
      }
      onClose();
    } catch (error) {
      const code = error instanceof ConflictError ? error.detail?.code : undefined;
      if (code === 'changed_elsewhere') setConflict(true);
      else if (code === 'field_name_taken') { setProblem({ name: m.nameTaken }); nameBox.current?.focus(); }
      else setProblem({ form: error instanceof InvalidRequestError ? error.message : m.failed });
    } finally {
      setBusy(false);
    }
  };

  return <Dialog title={field ? m.editTitle(field.name) : m.addField} closeLabel={m.close} onClose={close} onSubmit={() => void submit()}
    footer={asking ? <><span role="alert">{m.discardAsk}</span><button type="button" className="ghost" onClick={onClose}>{m.discard}</button><button type="button" autoFocus onClick={() => setAsking(false)}>{m.keep}</button></>
      : <><button type="button" className="ghost" onClick={close}>{m.cancel}</button><button type="submit" className="primary-action" disabled={busy || conflict}>{busy ? m.saving : field ? m.save : m.addField}</button></>}>
    {conflict && <div className="notice" role="alert"><span>{m.changed}</span> <button type="button" onClick={onReload}>{m.reload}</button></div>}
    <Field id={`${id}-name`} label={m.name} error={problem.name}>{(props) => <input {...props} ref={nameBox} autoFocus maxLength={80} autoComplete="off" placeholder={m.namePlaceholder}
      value={name} onChange={(event) => setName(event.target.value)} />}</Field>
    {field ? <div className="field"><span className="field-label">{m.type}</span><span>{m.types[field.type]}</span><span className="help field-note">{m.typeChange}</span></div>
      : <fieldset className="field-types"><legend className="field-label">{m.type}</legend>
        {types.map((value) => <label className="check-row" key={value}><input type="radio" name={`${id}-type`} checked={type === value} onChange={() => setType(value)} />
          <span>{m.types[value]} <small>{m.examples[value]}</small></span></label>)}
        <span className="help field-note">{m.typeFixed}</span></fieldset>}
    <div className="field-needed-row">
      <label className="field-inline field-needed"><input type="checkbox" checked={needed} onChange={(event) => setNeeded(event.target.checked)} />
        <span>{m.needed}<small>{m.neededHelp}</small></span></label>
      <HelpTip label={m.needed} text={m.neededTip} />
    </div>
    {type === 'dropdown' && <fieldset className="field-options"><legend className="sr-only">{m.optionsTitle}</legend>
      <div className="field-options-head"><span className="field-label" aria-hidden="true">{m.optionsTitle}</span><span>
        {kept.length > 1 && <button type="button" className="link-button" onClick={() => setOptions((current) => [...current].sort((a, b) => a.label.localeCompare(b.label)))}>{m.sort}</button>}
        <button type="button" onClick={() => insert([''])}>{m.addOption}</button></span></div>
      {kept.length > searchPast && <input type="search" aria-label={m.findOption} placeholder={m.findOption} value={find} onChange={(event) => setFind(event.target.value)}
        onKeyDown={(event) => { if (event.key === 'Enter') event.preventDefault(); }} />}
      <ol ref={list}>{shown.map((item) => {
        const at = kept.indexOf(item);
        const bad = problem.options && problem.at === item.key;
        const saved = item.id !== undefined && stored.has(item.id);
        return <li key={item.key} className={bad ? 'field-bad' : undefined}>
          <input data-key={item.key} aria-label={m.option(at + 1)} maxLength={500} value={item.label} aria-invalid={bad ? true : undefined}
            onChange={(event) => change(item.key, event.target.value)} onKeyDown={(event) => keys(event, item.key)} onPaste={(event) => paste(event, item)} />
          <RowMenu label={m.optionMenu(item.label, at + 1)} items={[
            ...(at > 0 ? [{ key: 'up', label: m.moveUp, onSelect: () => move(item.key, -1) }] : []),
            ...(at < kept.length - 1 ? [{ key: 'down', label: m.moveDown, onSelect: () => move(item.key, 1) }] : []),
            saved ? { key: 'archive', label: m.archive, onSelect: () => setOptions((current) => current.map((each) => (each.key === item.key ? { ...each, archived: true } : each))) }
              : { key: 'remove', label: m.remove, onSelect: () => setOptions((current) => current.filter((each) => each.key !== item.key)) },
          ]} />
          {bad && <span className="error-copy field-note" role="alert">{problem.options}</span>}
        </li>;
      })}</ol>
      {problem.options && problem.at === undefined && <span className="error-copy field-note" role="alert">{problem.options}</span>}
      {!all && !find && matching.length > drawn && <button type="button" className="link-button" onClick={() => setAll(true)}>{m.showAll(matching.length)}</button>}
      <span className="help field-note">{m.paste}</span>
      {gone.length > 0 && <div className="field-options-gone"><span className="field-label">{m.archivedOptions}</span>
        <ol>{gone.map((item) => <li key={item.key}><span>{item.label}</span>
          <button type="button" className="link-button" aria-label={m.restoreName(item.label)} onClick={() => setOptions((current) => current.map((each) => (each.key === item.key ? { ...each, archived: false } : each)))}>{m.restore}</button></li>)}</ol>
        <span className="help field-note">{m.archivedNote}</span></div>}
    </fieldset>}
    {problem.form && <p className="error-copy" role="alert">{problem.form}</p>}
  </Dialog>;
}
