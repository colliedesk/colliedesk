import { useId, useState } from 'react';
import type { Ref } from 'react';
import type { AILookupServerChange, AILookupTool } from '../../api/ai-lookups';
import { formatMonthDay } from '../../lib/format-date';
import { HelpTip } from '../../ui/help-tip';
import { LockIcon, SparklesIcon, TriangleAlertIcon } from '../../ui/icons';
import { aiLookupMessages as m } from './ai-lookup-messages';

// Choosing which tools of a server drafts may call, and for each how it finds the customer.

// How a ticked tool finds the customer: by the email Colliedesk fills into a field, or not at all, so it may
// answer about anyone. Undefined until the person says.
export interface Choice { on: boolean; mode?: 'email' | 'any'; field?: string }
export type Choices = Record<string, Choice>;

// A field that plainly takes the customer's email, filled in for the person when it is the only one.
const emailName = /^(customer|contact|user)?_?e-?mail(_?address)?$/i;
const stringFields = (tool: AILookupTool) => tool.arguments.filter((argument) => argument.type === 'string').map((argument) => argument.name);

// choiceOnOpen is what an open dialog shows for a tool: what was saved for an allowed one, nothing ticked for any other.
export function choiceOnOpen(tool: AILookupTool): Choice {
  if (!tool.allowed) return { on: false };
  return tool.customer_argument ? { on: true, mode: 'email', field: tool.customer_argument } : { on: true, mode: tool.any_customer ? 'any' : undefined };
}

// choiceOnTick fills in a tool a person just ticked: the field a changed tool used before (if it still has it; "any
// customer" is never chosen again for them), else the one field that is plainly the email.
export function choiceOnTick(tool: AILookupTool, kept: Choice | undefined): Choice {
  if (kept?.mode) return { ...kept, on: true };
  const fields = stringFields(tool);
  if (tool.changed_at) return tool.customer_argument && fields.includes(tool.customer_argument) ? { on: true, mode: 'email', field: tool.customer_argument } : { on: true };
  const plain = fields.filter((field) => emailName.test(field));
  return plain.length === 1 ? { on: true, mode: 'email', field: plain[0] } : { on: true };
}

export const unsaid = (choice: Choice) => choice.on && (!choice.mode || (choice.mode === 'email' && !choice.field));

// allowed is the whole list of tools to allow, as PATCH takes it, with the fingerprints shown on screen.
export function allowedTools(tools: AILookupTool[], choices: Choices): NonNullable<AILookupServerChange['tools']> {
  return tools.filter((tool) => choices[tool.name]?.on).map((tool) => {
    const choice = choices[tool.name]!;
    return { name: tool.name, fingerprint: tool.fingerprint, ...(choice.mode === 'email' ? { customer_argument: choice.field } : { any_customer: true }) };
  });
}

// reviewedTools names every changed tool the dialog showed: saving means the person has seen them.
export const reviewedTools = (tools: AILookupTool[]) => tools.filter((tool) => tool.changed_at !== null).map((tool) => ({ name: tool.name, fingerprint: tool.fingerprint }));

const descriptionLimit = 140;

export interface ToolPickerProps {
  tools: AILookupTool[];
  choices: Choices;
  onChoose: (name: string, choice: Choice) => void;
  // Ticked tools still missing how they find the customer, once a save was pressed.
  missing: ReadonlySet<string>;
  disabled: boolean;
  // Step 2 of adding says how many tools there are.
  counted: 'found' | 'ticked';
  toolLimit: number;
  // Allowed tools of the workspace outside this server.
  elsewhere: number;
  provider: string;
  manyServers: boolean;
  timezone: string;
  // Tools that changed while the dialog was open go up with the changed ones.
  conflicted: ReadonlySet<string>;
  searchRef?: Ref<HTMLInputElement>;
}

export function ToolPicker({ tools, choices, onChoose, missing, disabled, counted, toolLimit, elsewhere, provider, manyServers, timezone, conflicted, searchRef }: ToolPickerProps) {
  const [query, setQuery] = useState('');
  // The tools ticked when the dialog opened stay first: a tick does not move a row under the pointer.
  const [atOpen] = useState(() => new Set(tools.filter((tool) => choices[tool.name]?.on).map((tool) => tool.name)));
  const ticked = tools.filter((tool) => choices[tool.name]?.on).length;
  const full = elsewhere + ticked >= toolLimit;
  const words = query.trim().toLowerCase();
  const changed = (tool: AILookupTool) => tool.changed_at !== null || conflicted.has(tool.name);
  // A search never hides a ticked tool, nor a changed one: saving counts every changed tool as seen.
  const shown = tools.filter((tool) => !words || choices[tool.name]?.on || changed(tool) || [tool.name, tool.title, tool.description].some((text) => text?.toLowerCase().includes(words)));
  const byName = (a: AILookupTool, b: AILookupTool) => Number(atOpen.has(b.name)) - Number(atOpen.has(a.name)) || a.name.localeCompare(b.name);
  const groups = [
    { heading: m.groupChanged, tip: undefined, items: shown.filter(changed) },
    { heading: m.groupRead, tip: m.groupReadTip, items: shown.filter((tool) => !changed(tool) && tool.blocked_reason === null).sort(byName) },
    { heading: m.groupBlocked, tip: m.groupBlockedTip, items: shown.filter((tool) => !changed(tool) && tool.blocked_reason !== null) },
  ];
  return <>
    <p className="lk-consequence" data-quiet="consequence">{m.consequence(provider)}{manyServers && <> {m.passOn} <HelpTip label={m.passOnLabel} text={m.passOnTip} /></>}</p>
    <div className="lk-bar">
      {tools.length > 8 && <input ref={searchRef} type="search" aria-label={m.search} placeholder={m.search} value={query} onChange={(event) => setQuery(event.target.value)}
        onKeyDown={(event) => { if (event.key === 'Enter') event.preventDefault(); }} />}
      <span className="lk-count" aria-live="polite">{full ? m.full(toolLimit) : counted === 'found' ? m.found(tools.length, ticked) : m.ticked(ticked)}</span>
    </div>
    {words && shown.length === 0 && <p className="muted-copy">{m.noMatch}</p>}
    {groups.map((group) => group.items.length > 0 && <section className="lk-group" key={group.heading}>
      <span className="heading-with-tip"><h3>{group.heading}</h3>{group.tip && <HelpTip label={group.heading} text={group.tip} />}</span>
      <ul className="lk-tools">{group.items.map((tool) => <Tool key={tool.name} tool={tool} choice={choices[tool.name] ?? { on: false }} onChoose={onChoose}
        missing={missing.has(tool.name)} disabled={disabled} full={full} changed={changed(tool)} timezone={timezone} />)}</ul>
    </section>)}
  </>;
}

function Tool({ tool, choice, onChoose, missing, disabled, full, changed, timezone }: { tool: AILookupTool; choice: Choice; onChoose: ToolPickerProps['onChoose'];
  missing: boolean; disabled: boolean; full: boolean; changed: boolean; timezone: string }) {
  const id = useId();
  const [all, setAll] = useState(false);
  // What was last chosen for the tool, kept while it is unticked.
  const [kept, setKept] = useState<Choice>();
  const blocked = tool.blocked_reason !== null;
  const label = tool.title || tool.name;
  // A changed tool is read again in full.
  const long = !changed && tool.description.length > descriptionLimit;
  const description = !tool.description ? m.noDescription : long && !all ? `${tool.description.slice(0, descriptionLimit)}…` : tool.description;
  const why = blocked ? m.blocked[tool.blocked_reason!] : undefined;
  const warned = blocked ? tool.blocked_reason === 'not_offered' : true;
  // A tool that changed while the dialog was open but was never allowed has the dialog's own message, not this line.
  const reason = why ?? (tool.changed_at ? m.changedSince(formatMonthDay(tool.changed_at, timezone)) : undefined);
  return <li className="lk-tool" data-blocked={blocked || undefined}>
    <input type="checkbox" id={id} data-tool={tool.name} checked={choice.on} disabled={disabled || blocked || (!choice.on && full)} aria-describedby={`${id}-what${reason ? ` ${id}-why` : ''}`}
      onChange={(event) => {
        if (event.target.checked) onChoose(tool.name, choiceOnTick(tool, kept));
        else { setKept(choice); onChoose(tool.name, { on: false }); }
      }} />
    <div className="lk-tool-main">
      <label className="lk-tool-name" htmlFor={id}><strong>{label}</strong>{tool.title && <span className="ai-mono">{tool.name}</span>}</label>
      <p id={`${id}-what`}>{description}</p>
      {long && <button type="button" className="link-button" aria-expanded={all} aria-label={all ? m.readLessAbout(label) : m.readAllAbout(label)} onClick={() => setAll(!all)}>{all ? m.readLess : m.readAll}</button>}
      {reason && <p id={`${id}-why`} className={warned ? 'lk-changed' : 'lk-why'}>{reason}</p>}
      {choice.on && <Who tool={tool} choice={choice} onChoose={onChoose} missing={missing} disabled={disabled} />}
    </div>
  </li>;
}

const Fills = ({ field, rest, tip }: { field?: string; rest: string[]; tip?: boolean }) => <dl className="lk-fills">
  {field && <div><LockIcon /><dt>{m.colliedeskFills}</dt> <dd><code className="ai-mono">{field}</code> {m.withEmail}</dd></div>}
  {rest.length > 0 && <div><SparklesIcon /><dt>{m.aiFills}</dt> <dd><code className="ai-mono">{rest.join(', ')}</code>{tip && <> <HelpTip label={m.aiFillsLabel} text={m.aiFillsTip} /></>}</dd></div>}
</dl>;

const Risk = ({ text }: { text: string }) => <div className="lk-risk" data-quiet="consequence"><TriangleAlertIcon /><p>{text}</p></div>;

// Who asks how the ticked tool finds the customer, and says what follows from the answer.
function Who({ tool, choice, onChoose, missing, disabled }: { tool: AILookupTool; choice: Choice; onChoose: ToolPickerProps['onChoose']; missing: boolean; disabled: boolean }) {
  const name = useId();
  const fields = stringFields(tool);
  const names = tool.arguments.map((argument) => argument.name);
  const label = tool.title || tool.name;
  const choose = (next: Partial<Choice>) => onChoose(tool.name, { ...choice, ...next });
  if (fields.length === 0) {
    return <div className="lk-who">
      <div className="lk-option"><label><input type="checkbox" data-who={tool.name} disabled={disabled} checked={choice.mode === 'any'}
        onChange={(event) => choose({ mode: event.target.checked ? 'any' : undefined })} /><span>{m.allowAny}</span></label></div>
      {names.length > 0 && <Fills rest={names} />}
      <Risk text={names.length > 0 ? m.anyRisk : m.nobodyRisk} />
      {missing && <p role="alert" className="error-copy lk-error">{m.tickOrUntick}</p>}
    </div>;
  }
  const only = fields.length === 1 ? fields[0] : undefined;
  return <fieldset className="lk-who">
    <legend>{m.howFinds}</legend>
    <div className="lk-option">
      <label><input type="radio" name={name} data-who={tool.name} disabled={disabled} checked={choice.mode === 'email'}
        onChange={() => choose({ mode: 'email', field: choice.field ?? only })} /><span>{m.byEmail}</span></label>
      {only ? <code className="ai-mono">{only}</code>
        : <select aria-label={m.emailFieldOf(label)} disabled={disabled} value={choice.field ?? ''} onChange={(event) => choose({ mode: 'email', field: event.target.value || undefined })}>
          <option value="">{m.pickField}</option>{fields.map((field) => <option key={field} value={field}>{field}</option>)}</select>}
    </div>
    <div className="lk-option"><label><input type="radio" name={name} disabled={disabled} checked={choice.mode === 'any'} onChange={() => choose({ mode: 'any' })} /><span>{m.anotherWay}</span></label></div>
    {choice.mode === 'email' && choice.field && <Fills field={choice.field} rest={names.filter((field) => field !== choice.field)} tip />}
    {choice.mode === 'any' && <><Fills rest={names} /><Risk text={m.anyRisk} /></>}
    {missing && <p role="alert" className="error-copy lk-error">{m.sayHow}</p>}
  </fieldset>;
}
