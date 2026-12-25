import { QueryClientContext } from '@tanstack/react-query';
import { useContext, useEffect, useState } from 'react';
import { fieldsApi, fieldsKey } from '../../../api/conversation-fields';
import type { ConversationField } from '../../../api/conversation-fields';
import { ChevronRightIcon } from '../../../ui/icons';
import { conditionOf, conditionText } from './field-conditions';
import type { Condition } from './field-conditions';
import { fieldMessages as m, numberOf, plain } from './field-messages';
import './field-filter.css';

// Past this many fields, and options of one field, a search is offered.
const manyFields = 8;
const manyOptions = 20;

// The definitions, archived ones too, once they are wanted: through the app's query cache, so Settings reloads them.
export function useFieldList(asked: boolean): ConversationField[] | undefined {
  const client = useContext(QueryClientContext);
  const [list, setList] = useState<ConversationField[]>();
  useEffect(() => {
    if (!asked) return undefined;
    let live = true;
    const load = client ? client.fetchQuery({ queryKey: fieldsKey, queryFn: fieldsApi.list, staleTime: 30_000 }) : fieldsApi.list();
    load.then((value) => { if (live) setList(value.items); }, () => {});
    return () => { live = false; };
  }, [client, asked]);
  return list;
}

// The Fields group of the Filter menu: one closed row per field, those filtered on open when the menu is.
// The server takes no more conditions than this in one list.
const mostConditions = 20;

export function FieldFilter({ value, opened, onChange }: { value: string[]; opened: boolean; onChange: (conditions: string[]) => void }) {
  const list = useFieldList(opened || value.length > 0);
  const [find, setFind] = useState('');
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const chosen = value.map(conditionOf);
  const offered = (list ?? []).filter((field) => !field.archived_at || chosen.some((item) => item.field === field.id));
  if (offered.length === 0) return null;
  const shown = find ? offered.filter((field) => plain(field.name).includes(plain(find))) : offered;
  return <fieldset><legend>{m.fields}</legend>
    {offered.length > manyFields && <input className="ff-find" type="search" aria-label={m.findField} placeholder={m.findField} value={find} onChange={(event) => setFind(event.target.value)} />}
    {value.length >= mostConditions && <p className="filter-hint">{m.filterFull(mostConditions)}</p>}
    {shown.map((field) => {
      const own = chosen.filter((item) => item.field === field.id);
      const open = expanded[field.id] ?? own.length > 0;
      // A range is one choice, however it is written.
      const count = own.length - (own.some((item) => item.op === 'min') && own.some((item) => item.op === 'max') ? 1 : 0);
      return <div className="ff-field" key={field.id}>
        <button type="button" className="ff-head" aria-expanded={open} onClick={() => setExpanded({ ...expanded, [field.id]: !open })}>
          <ChevronRightIcon /><span>{field.archived_at ? m.archived(field.name) : field.name}</span>{count > 0 && <small>{m.on(count)}</small>}</button>
        {open && <FieldBody field={field} own={own} room={mostConditions - (value.length - own.length)} onChange={(next) => onChange([...value.filter((raw) => conditionOf(raw).field !== field.id), ...next])} />}
      </div>;
    })}
    {shown.length === 0 && <p className="filter-hint">{m.noField}</p>}
  </fieldset>;
}

function FieldBody({ field, own, room, onChange }: {
  field: ConversationField; own: Condition[];
  // How many conditions this field may hold.
  room: number; onChange: (conditions: string[]) => void;
}) {
  const [find, setFind] = useState('');
  const any = `${field.id}.any`;
  const raws = own.map((item) => item.raw);
  // "Any value" stands alone; choosing anything else takes it off.
  const others = raws.filter((raw) => raw !== any);
  const check = (raw: string, label: string) => {
    const ticked = raw === any ? [any] : [...others, raw];
    return <label className="check-row" key={raw}>
      <input type="checkbox" checked={raws.includes(raw)} disabled={!raws.includes(raw) && ticked.length > room}
        onChange={(event) => onChange(event.currentTarget.checked ? ticked : raws.filter((item) => item !== raw))} /><span>{label}</span></label>;
  };
  // Whether a box that is empty now may take a value beside the conditions it leaves standing.
  const full = (...ops: string[]) => others.filter((raw) => !ops.includes(conditionOf(raw).op)).length >= room;
  // An archived option is listed only while it is filtered on.
  const options = field.options.filter((option) => !option.archived || raws.includes(`${field.id}.${option.id}`));
  const matches = find ? options.filter((option) => plain(option.label).includes(plain(find))) : options;
  return <div className="ff-body" role="group" aria-label={field.name}>
    {field.type === 'dropdown' && <>
      {options.length > manyOptions && <input className="ff-find" type="search" aria-label={m.findOptionOf(field.name)} placeholder={m.findOption} value={find} onChange={(event) => setFind(event.target.value)} />}
      <div className="ff-options">{matches.map((option) => check(`${field.id}.${option.id}`, option.archived ? m.optionArchived(option.label) : option.label))}
        {matches.length === 0 && options.length > 0 && <p className="filter-hint">{m.noOption}</p>}</div></>}
    {field.type === 'text' && <Exact field={field.id} value={own.find((item) => item.op === 'is')?.value ?? ''} full={full('is')}
      apply={(text) => onChange([...others.filter((raw) => conditionOf(raw).op !== 'is'), ...(text ? [conditionText(field.id, 'is', text)] : [])])} />}
    {(field.type === 'number' || field.type === 'date') && <Range kind={field.type} field={field.id} from={own.find((item) => item.op === 'min')?.value ?? ''} to={own.find((item) => item.op === 'max')?.value ?? ''}
      full={(set) => full('min', 'max') || (set && others.filter((raw) => !['min', 'max'].includes(conditionOf(raw).op)).length + 1 >= room)}
      apply={(from, to) => onChange([...others.filter((raw) => !['min', 'max'].includes(conditionOf(raw).op)),
        ...(from ? [conditionText(field.id, 'min', from)] : []), ...(to ? [conditionText(field.id, 'max', to)] : [])])} />}
    {check(any, m.anyValue)}
    {check(`${field.id}.none`, m.emptyValue)}
  </div>;
}

// "Is exactly" applies on Enter or when the box is left.
function Exact({ field, value, full, apply }: { field: string; value: string; full: boolean; apply: (text: string) => void }) {
  const [text, setText] = useState(value);
  useEffect(() => setText(value), [value]);
  const commit = () => { if (text.trim() !== value) apply(text.trim()); };
  return <div className="ff-is field"><label className="field-label" htmlFor={`ff-${field}`}>{m.isExactly}</label>
    <input id={`ff-${field}`} enterKeyHint="search" value={text} disabled={!value && full} onChange={(event) => setText(event.target.value)} onBlur={commit}
      onKeyDown={(event) => { if (event.key === 'Enter' && !event.nativeEvent.isComposing) { event.preventDefault(); commit(); } }} /></div>;
}

// From and To apply when a box is left; a wrong value or a range the wrong way round is said and not applied.
function Range({ kind, field, from, to, full, apply }: {
  kind: 'number' | 'date'; field: string; from: string; to: string;
  // Whether there is no room for one more condition, the other box being filled or not.
  full: (otherSet: boolean) => boolean; apply: (from: string, to: string) => void;
}) {
  const [low, setLow] = useState(from);
  const [high, setHigh] = useState(to);
  const [problem, setProblem] = useState<{ text: string; low?: boolean; high?: boolean }>();
  useEffect(() => setLow(from), [from]);
  useEffect(() => setHigh(to), [to]);
  const commit = () => {
    const [a, b] = kind === 'number' ? [numberOf(low), numberOf(high)] : [low, high];
    if (a === undefined || b === undefined) { setProblem({ text: m.numberFormat, low: a === undefined, high: b === undefined }); return; }
    if (a && b && (kind === 'number' ? Number(a) > Number(b) : a > b)) { setProblem({ text: kind === 'number' ? m.fromMore : m.fromAfter, low: true, high: true }); return; }
    setProblem(undefined);
    if (a !== from || b !== to) apply(a, b);
  };
  const box = (name: string, value: string, set: (value: string) => void, invalid?: boolean, off?: boolean) => <div className="field">
    <label className="field-label" htmlFor={`ff-${field}-${name}`}>{name}</label>
    <input id={`ff-${field}-${name}`} {...(kind === 'date' ? { type: 'date' } : { inputMode: 'decimal' as const })} value={value} aria-invalid={invalid || undefined} disabled={off}
      onChange={(event) => set(event.target.value)} onBlur={commit}
      onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); commit(); } }} /></div>;
  return <>
    <div className="ff-range" data-kind={kind}>{box(m.from, low, setLow, problem?.low, !from && full(Boolean(to)))}{box(m.to, high, setHigh, problem?.high, !to && full(Boolean(from)))}</div>
    {problem && <p className="error-copy" role="alert">{problem.text}</p>}
  </>;
}
