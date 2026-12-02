import { useEffect, useId, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { ChangedElsewhereError, ConflictError, InvalidRequestError } from '../../../api/client';
import type { ArrivalRule, ArrivalRuleCondition, ArrivalRuleInput } from '../../../api/arrival-rules';
import { messages } from '../../../messages';
import { Choice } from '../../../ui/choice';
import { HelpTip, LockedReason } from '../../../ui/help-tip';
import { PlusIcon, TriangleAlertIcon, XIcon } from '../../../ui/icons';
import { Sheet } from '../../../ui/sheet';
import { useConfirmDrop, useUnsavedText } from '../settings-edits';
import { ruleMessages as m } from './rule-messages';
import { priorityMark, ruleLines } from './rule-summary';

type Field = ArrivalRuleCondition['field'];
type Priority = NonNullable<ArrivalRule['actions']['priority']>;
type Status = NonNullable<ArrivalRule['actions']['status']>;
const fields: Field[] = ['from', 'from_domain', 'to', 'subject', 'body'];
const priorities: Priority[] = ['urgent', 'high', 'normal', 'low'];
const statuses: Status[] = ['open', 'pending', 'resolved', 'closed', 'spam'];
export const maxConditions = 10;
export const maxTags = 10;

export interface Person { id: string; name: string }
export interface TagChoice { id: string; name: string }

// What the form holds: the rule as the person is writing it.
export interface RuleDraft {
  name: string;
  match: 'all' | 'any';
  conditions: ArrivalRuleCondition[];
  assigneeId: string;
  tagIds: string[];
  priority: Priority | '';
  status: Status | '';
}

export const emptyDraft = (): RuleDraft => ({ name: '', match: 'all', conditions: [{ field: 'subject', value: '' }], assigneeId: '', tagIds: [], priority: '', status: '' });
export const draftOf = (rule: ArrivalRule): RuleDraft => ({
  name: rule.name, match: rule.match, conditions: rule.conditions.map((condition) => ({ ...condition })),
  assigneeId: rule.actions.assignee?.id ?? '', tagIds: rule.actions.tags.map((tag) => tag.id), priority: rule.actions.priority ?? '', status: rule.actions.status ?? '',
});
// inputOf is the request body of a draft: values trimmed, the actions as one whole object.
export const inputOf = (draft: RuleDraft, enabled = true): ArrivalRuleInput => ({
  name: draft.name.trim(), enabled, match: draft.match,
  conditions: draft.conditions.map((condition) => ({ field: condition.field, value: condition.value.trim() })),
  actions: { assignee_id: draft.assigneeId || null, tag_ids: draft.tagIds, priority: draft.priority || null, status: draft.status || null },
});

const domain = /^(?!-)[a-z0-9-]+(\.[a-z0-9-]+)+$/i;
const address = /^[^@\s]+@[^@\s]+\.[^@\s]+$/;

// Problems of a draft, keyed as the server keys them (name, conditions.<index from 0>, actions), so the form shows
// one way whichever found them.
export interface Problems { name?: string; conditions: Record<number, string>; actions?: string; form?: string; stale?: boolean }
export function checkDraft(draft: RuleDraft): Problems {
  const problems: Problems = { conditions: {} };
  if (!draft.name.trim()) problems.name = m.nameRequired;
  draft.conditions.forEach((condition, index) => {
    const value = condition.value.trim();
    if (condition.field === 'from_domain') problems.conditions[index] = !value ? m.domainRequired : domain.test(value) ? '' : m.domainInvalid;
    else if (condition.field === 'from' || condition.field === 'to') problems.conditions[index] = !value ? m.addressRequired : address.test(value) ? '' : m.addressInvalid;
    else problems.conditions[index] = value ? '' : m.wordsRequired;
    if (!problems.conditions[index]) delete problems.conditions[index];
  });
  if (!draft.assigneeId && draft.tagIds.length === 0 && !draft.priority && !draft.status) problems.actions = m.actionRequired;
  return problems;
}
const count = (problems: Problems) => (problems.name ? 1 : 0) + Object.keys(problems.conditions).length + (problems.actions ? 1 : 0);

// refusedProblems reads what the server refused into the form's problems: a field it names goes to that field, a
// conflict to the top of the form.
export function refusedProblems(error: unknown, name: string): Problems {
  const problems: Problems = { conditions: {} };
  if (error instanceof ChangedElsewhereError) return { ...problems, form: m.stale, stale: true };
  if (error instanceof ConflictError && error.detail?.code === 'rule_name_taken') return { ...problems, name: m.nameTaken(name) };
  if (error instanceof ConflictError && error.detail?.code === 'rule_limit') return { ...problems, form: m.limit };
  const fieldsRefused = error instanceof InvalidRequestError ? error.detail?.fields as Record<string, unknown> | undefined : undefined;
  if (fieldsRefused && typeof fieldsRefused === 'object') {
    for (const [key, value] of Object.entries(fieldsRefused)) {
      const text = typeof value === 'string' ? value : m.actionFailed;
      const condition = /^conditions\.(\d+)\./.exec(key);
      if (key === 'name') problems.name = text;
      else if (condition) problems.conditions[Number(condition[1])] = text;
      else if (key.startsWith('actions')) problems.actions = text;
      else problems.form = text;
    }
    return problems;
  }
  return { ...problems, form: error instanceof InvalidRequestError ? error.message : m.actionFailed };
}

interface EditorProps {
  // rule is the rule being edited; none for a new one.
  rule?: ArrivalRule;
  agents: Person[];
  tags: TagChoice[];
  // save resolves when the server took the rule and rejects with its refusal.
  onSave: (draft: RuleDraft) => Promise<unknown>;
  onClose: () => void;
  // onReload reads the list again after a refusal because someone saved the rule meanwhile.
  onReload: () => Promise<ArrivalRule | undefined>;
}

// RuleEditor is New rule and Edit rule: a sheet with the name, the conditions and what the rule does. It checks what it
// can before it sends, puts each refusal beside its field, and asks before it drops what was typed.
export function RuleEditor({ rule, agents, tags, onSave, onClose, onReload }: EditorProps) {
  const [saved, setSaved] = useState<RuleDraft>(() => (rule ? draftOf(rule) : emptyDraft()));
  const [draft, setDraft] = useState<RuleDraft>(saved);
  // server holds what the server refused, each part until its field changes; shown turns the form's own checks on
  // after the first try.
  const [server, setServer] = useState<Problems>({ conditions: {} });
  const [shown, setShown] = useState(false);
  const [saving, setSaving] = useState(false);
  const [base, setBase] = useState(rule);
  const changed = JSON.stringify(draft) !== JSON.stringify(saved);
  useUnsavedText('rule-editor', changed);
  const confirmDrop = useConfirmDrop();
  const close = () => { if (confirmDrop('rule-editor')) onClose(); };
  const ids = useId();
  const form = useRef<HTMLFormElement>(null);
  // A field just added takes the focus: a new condition its select.
  const [focusCondition, setFocusCondition] = useState<number>();
  useEffect(() => {
    if (focusCondition === undefined) return;
    form.current?.querySelector<HTMLSelectElement>(`[data-condition="${focusCondition}"]`)?.focus();
    setFocusCondition(undefined);
  }, [focusCondition]);
  // After a refusal the focus goes to the first field that is wrong.
  const [focusProblem, setFocusProblem] = useState(0);
  useEffect(() => {
    if (focusProblem === 0) return;
    form.current?.querySelector<HTMLElement>('[aria-invalid="true"], .rule-form-alert button, [data-actions-problem]')?.focus();
  }, [focusProblem]);

  // A change takes away what the server said about that field (and its line at the top, unless it was a conflict).
  const set = (change: Partial<RuleDraft>, condition?: number | 'all') => {
    setDraft((current) => ({ ...current, ...change }));
    setServer((current) => {
      const conditions = condition === 'all' ? {} : { ...current.conditions };
      if (typeof condition === 'number') delete conditions[condition];
      const actions = ['assigneeId', 'tagIds', 'priority', 'status'].some((key) => key in change);
      return { ...current, conditions, name: 'name' in change ? undefined : current.name, actions: actions ? undefined : current.actions, form: current.stale ? current.form : undefined };
    });
  };
  const setCondition = (index: number, change: Partial<ArrivalRuleCondition>) =>
    set({ conditions: draft.conditions.map((condition, at) => (at === index ? { ...condition, ...change } : condition)) }, index);
  const removeCondition = (index: number) => {
    const rest = draft.conditions.filter((_, at) => at !== index);
    set({ conditions: rest.length > 0 ? rest : [{ field: draft.conditions[index]?.field ?? 'subject', value: '' }] }, 'all');
    setFocusCondition(Math.max(0, Math.min(index, rest.length - 1)));
  };
  const addCondition = () => {
    if (draft.conditions.length >= maxConditions) return;
    set({ conditions: [...draft.conditions, { field: 'subject', value: '' }] }, draft.conditions.length);
    setFocusCondition(draft.conditions.length);
  };
  // What is shown: the form's own checks once a save was tried, kept in step with what is typed, and what the server refused.
  const own = shown ? checkDraft(draft) : { conditions: {} };
  const visible: Problems = { name: own.name ?? server.name, actions: own.actions ?? server.actions, form: server.form, stale: server.stale,
    conditions: { ...server.conditions, ...own.conditions } };

  const submit = async (event?: FormEvent) => {
    event?.preventDefault();
    if (saving) return;
    setShown(true);
    if (count(checkDraft(draft)) > 0) { setServer({ conditions: {} }); setFocusProblem((at) => at + 1); return; }
    setSaving(true);
    try {
      await onSave(draft);
      setSaved(draft);
    } catch (error) {
      setServer(refusedProblems(error, draft.name.trim()));
      setFocusProblem((at) => at + 1);
    } finally {
      setSaving(false);
    }
  };
  const reload = async () => {
    const fresh = await onReload();
    if (!fresh) { onClose(); return; }
    setBase(fresh);
    const next = draftOf(fresh);
    setSaved(next);
    setDraft(next);
    setServer({ conditions: {} });
    setShown(false);
  };

  const problemCount = count(visible);
  const people = useMemo(() => {
    const assignee = base?.actions.assignee;
    // A rule that assigns someone deactivated keeps them chosen, marked, until the person picks another.
    return assignee && !assignee.active && !agents.some((agent) => agent.id === assignee.id) ? [...agents, { id: assignee.id, name: m.deactivated(assignee.name) }] : agents;
  }, [agents, base]);
  const inactive = base?.actions.assignee && !base.actions.assignee.active && draft.assigneeId === base.actions.assignee.id ? base.actions.assignee : undefined;
  const status = saving ? m.saving : visible.form || problemCount > 0 ? m.notSaved : rule ? '' : m.addedAtEnd;
  const failed = !saving && Boolean(visible.form || problemCount > 0);

  return (
    <Sheet title={rule ? m.editTitle : m.newTitle} closeLabel={m.close} onClose={close}
      footer={<>
        <span className={failed ? 'rule-save-state error-copy' : 'rule-save-state'} role={failed ? 'alert' : 'status'}>{status}</span>
        <button type="button" onClick={close}>{m.cancel}</button>
        <button type="button" className="primary-action" disabled={saving} onClick={() => void submit()}>{rule ? m.saveRule : m.addRule}</button>
      </>}>
      <form ref={form} className="rule-form" noValidate onSubmit={(event) => void submit(event)}>
        {visible.form ? <p role="alert" className="error-copy rule-form-alert">{visible.form}
          {visible.stale && <button type="button" onClick={() => void reload()}>{m.reload}</button>}</p>
          : problemCount > 0 && <p role="alert" className="error-copy rule-form-alert">{m.problems(problemCount)}</p>}
        <div className={visible.name ? 'field field-bad' : 'field'}>
          <label htmlFor={`${ids}-name`}>{m.name}</label>
          <input id={`${ids}-name`} value={draft.name} maxLength={80} autoFocus={!rule} aria-invalid={visible.name ? true : undefined}
            aria-describedby={visible.name ? `${ids}-name-error` : undefined} onChange={(event) => set({ name: event.target.value })} />
          {visible.name && <p id={`${ids}-name-error`} className="field-note error-copy">{visible.name}</p>}
        </div>
        <fieldset>
          <legend>{m.whenLegend}</legend>
          <div className="rule-match"><span>{m.matchesPrefix}</span>
            <Choice legend={m.matchLegend} hideLegend value={draft.match} onChange={(match) => set({ match })}
              items={[{ value: 'all', label: m.all }, { value: 'any', label: m.any }]} />
            <span>{m.matchesSuffix}</span>
            <HelpTip label={m.conditionsLabel} text={m.conditionsTip} />
          </div>
          <ol className="rule-conds">
            {draft.conditions.map((condition, index) => {
              const problem = visible.conditions[index];
              const n = index + 1;
              return [
                index > 0 && <li key={`join-${index}`} className="rule-cond-join" aria-hidden="true">{draft.match === 'any' ? m.or : m.and}</li>,
                <li key={`condition-${index}`} className={problem ? 'rule-cond field-bad' : 'rule-cond'}>
                  <select data-condition={index} aria-label={m.conditionField(n)} value={condition.field} onChange={(event) => setCondition(index, { field: event.target.value as Field })}>
                    {fields.map((field) => <option key={field} value={field}>{m.fieldLabels[field]}</option>)}
                  </select>
                  <input className="field-value" aria-label={m.conditionValue(n)} value={condition.value} maxLength={200} placeholder={m.placeholders[condition.field]}
                    aria-invalid={problem ? true : undefined} aria-describedby={problem ? `${ids}-c${index}` : undefined}
                    onChange={(event) => setCondition(index, { value: event.target.value })} />
                  <button type="button" className="icon-button" aria-label={m.removeCondition(n)} data-tip={m.remove} onClick={() => removeCondition(index)}><XIcon /></button>
                  {problem && <p id={`${ids}-c${index}`} className="field-note error-copy">{problem}</p>}
                </li>,
              ];
            })}
          </ol>
          {draft.conditions.length >= maxConditions ? <p className="field-note" data-quiet="state">{m.conditionsFull}</p>
            : <button type="button" className="rule-add" onClick={addCondition}><PlusIcon />{m.addCondition}</button>}
        </fieldset>
        <fieldset aria-describedby={visible.actions ? `${ids}-actions` : undefined}>
          <legend>{m.thenLegend}</legend>
          {visible.actions && <p id={`${ids}-actions`} className="field-note error-copy" tabIndex={-1} data-actions-problem>{visible.actions}</p>}
          <div className="rule-actions">
            <div className="rule-action">
              <label htmlFor={`${ids}-assign`}>{m.assignTo}</label>
              <select id={`${ids}-assign`} value={draft.assigneeId} onChange={(event) => set({ assigneeId: event.target.value })}>
                <option value="">{m.dontAssign}</option>
                {people.map((person) => <option key={person.id} value={person.id}>{person.name}</option>)}
              </select>
              {inactive && <p className="field-note warn-copy" data-quiet="state"><TriangleAlertIcon /><span>{m.assigneeGone(inactive.name)}</span></p>}
            </div>
            <TagPicker tags={tags} known={base?.actions.tags ?? []} chosen={draft.tagIds} onChange={(tagIds) => set({ tagIds })} />
            <div className="rule-action">
              <label htmlFor={`${ids}-priority`}>{m.priorityLabel}</label>
              <select id={`${ids}-priority`} value={draft.priority} onChange={(event) => set({ priority: event.target.value as Priority | '' })}>
                <option value="">{m.dontChange}</option>
                {priorities.map((priority) => <option key={priority} value={priority}>{`${priorityMark[priority]} ${messages.priorities[priority]}`}</option>)}
              </select>
            </div>
            <div className="rule-action">
              <label htmlFor={`${ids}-status`}>{m.statusLabel}</label>
              <select id={`${ids}-status`} value={draft.status} onChange={(event) => set({ status: event.target.value as Status | '' })}>
                <option value="">{m.dontChange}</option>
                {statuses.map((status) => <option key={status} value={status}>{messages.statuses[status]}</option>)}
              </select>
              <p className="field-note" data-quiet="consequence">{m.statusQuiet}</p>
            </div>
          </div>
        </fieldset>
      </form>
    </Sheet>
  );
}

// TagPicker is Add tags: the tags chosen as chips, and Add tag opening a list to find and tick tags, up to 10.
function TagPicker({ tags, known, chosen, onChange }: { tags: TagChoice[]; known: TagChoice[]; chosen: string[]; onChange: (ids: string[]) => void }) {
  const [open, setOpen] = useState(false);
  const [find, setFind] = useState('');
  const button = useRef<HTMLButtonElement>(null);
  const labelId = useId();
  const nameOf = (id: string) => tags.find((tag) => tag.id === id)?.name ?? known.find((tag) => tag.id === id)?.name ?? id;
  const full = chosen.length >= maxTags;
  const shown = tags.filter((tag) => tag.name.toLowerCase().includes(find.trim().toLowerCase()));
  const closeMenu = () => { setOpen(false); setFind(''); button.current?.focus(); };
  return (
    <div className="rule-action">
      <span className="field-label" id={labelId}>{m.addTags}</span>
      <div className="rule-tags" role="group" aria-labelledby={labelId}>
        {chosen.map((id) => <span key={id} className="rule-tag"><span>{nameOf(id)}</span>
          <button type="button" className="icon-button" aria-label={m.removeTag(nameOf(id))} onClick={() => onChange(chosen.filter((other) => other !== id))}><XIcon /></button></span>)}
        <button ref={button} type="button" aria-expanded={open} onClick={() => (open ? closeMenu() : setOpen(true))}><PlusIcon />{m.addTag}</button>
      </div>
      {open && <div className="rule-tag-menu" role="group" aria-label={m.tagsToAdd}
        onKeyDown={(event) => { if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); closeMenu(); } }}>
        <input type="search" aria-label={m.findTag} placeholder={m.findTag} value={find} autoFocus onChange={(event) => setFind(event.target.value)} />
        {shown.length === 0 && <p className="field-note">{m.noTagsFound}</p>}
        {shown.map((tag) => {
          const on = chosen.includes(tag.id);
          return <label key={tag.id}><input type="checkbox" checked={on} disabled={!on && full}
            onChange={() => onChange(on ? chosen.filter((id) => id !== tag.id) : [...chosen, tag.id])} />{tag.name}</label>;
        })}
      </div>}
      {full && <p className="field-note" data-quiet="state">{m.tagsFull}</p>}
    </div>
  );
}

// RuleView is a rule opened by someone who reads rules but may not change them: what it checks and does, and its state.
export function RuleView({ rule, place, total, onClose }: { rule: ArrivalRule; place: number; total: number; onClose: () => void }) {
  const lines = ruleLines(rule);
  return (
    <Sheet title={rule.name} closeLabel={m.close} onClose={onClose}
      footer={<><span className="heading-with-tip"><span>{m.adminsOnly}</span><LockedReason label={m.adminsOnlyLabel} text={m.adminsOnlyTip} /></span>
        <button type="button" onClick={onClose}>{m.close}</button></>}>
      <dl className="rule-view">
        <div><dt>{m.name}</dt><dd>{rule.name}</dd></div>
        <div><dt>{m.viewWhen(rule.match)}</dt><dd>{lines.conditions.map((line, index) => <span key={index}>{index > 0 && <br />}{line}</span>)}</dd></div>
        <div><dt>{m.thenLegend}</dt><dd>{lines.actions.length === 0 ? m.nothing : lines.actions.map((line, index) => <span key={index}>{index > 0 && <br />}{line}</span>)}</dd></div>
        <div><dt>{m.state}</dt><dd>{m.stateLine(rule.enabled, place, total, rule.matched_count)}</dd></div>
      </dl>
    </Sheet>
  );
}
