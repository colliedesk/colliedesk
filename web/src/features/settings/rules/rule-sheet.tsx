import { useEffect, useId, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { ChangedElsewhereError, ConflictError, InvalidRequestError } from '../../../api/client';
import { ruleWaitStates } from '../../../api/arrival-rules';
import type { ArrivalRule, ArrivalRuleCondition, ArrivalRuleInput, RuleWaitState } from '../../../api/arrival-rules';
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
// A rule after a wait keeps one condition of the ten for itself (the server stores its wait as one): 9 are left.
export const maxTimeConditions = 9;
export const maxTags = 10;
const maxHours = 8760;

export interface Person { id: string; name: string }
export interface TagChoice { id: string; name: string }

// What the form holds: the rule as the person is writing it.
export type Trigger = ArrivalRule['trigger'];
export interface RuleDraft {
  // trigger: on arrival or after a wait. The wait stays in the draft while it is an arrival rule (switching back keeps
  // it) and is sent only with a rule after a wait; hours are as typed.
  trigger: Trigger;
  waitState: RuleWaitState;
  waitHours: string;
  name: string;
  match: 'all' | 'any';
  conditions: ArrivalRuleCondition[];
  assigneeId: string;
  tagIds: string[];
  priority: Priority | '';
  status: Status | '';
}

// A new rule after a wait starts as the common case (waiting on the team for 24 hours) and with no condition.
export const emptyDraft = (trigger: Trigger = 'arrival'): RuleDraft => ({ trigger, waitState: 'waiting_on_team', waitHours: '24', name: '', match: 'all',
  conditions: trigger === 'time' ? [] : [{ field: 'subject', value: '' }], assigneeId: '', tagIds: [], priority: '', status: '' });
export const draftOf = (rule: ArrivalRule): RuleDraft => ({
  trigger: rule.trigger, waitState: rule.wait?.state ?? 'waiting_on_team', waitHours: String(rule.wait?.hours ?? 24),
  name: rule.name, match: rule.match, conditions: rule.conditions.map((condition) => ({ ...condition })),
  assigneeId: rule.actions.assignee?.id ?? '', tagIds: rule.actions.tags.map((tag) => tag.id), priority: rule.actions.priority ?? '', status: rule.actions.status ?? '',
});
// inputOf is the request body of a draft: values trimmed, the actions as one whole object.
// A rule after a wait sends its wait and always matches every condition.
export const inputOf = (draft: RuleDraft, enabled = true): ArrivalRuleInput => ({
  name: draft.name.trim(), enabled, trigger: draft.trigger,
  ...(draft.trigger === 'time' ? { wait: { state: draft.waitState, hours: Number(draft.waitHours.trim()) }, match: 'all' as const } : { match: draft.match }),
  conditions: draft.conditions.map((condition) => ({ field: condition.field, value: condition.value.trim() })),
  actions: { assignee_id: draft.assigneeId || null, tag_ids: draft.tagIds, priority: draft.priority || null, status: draft.status || null },
});

const domain = /^(?!-)[a-z0-9-]+(\.[a-z0-9-]+)+$/i;
const address = /^[^@\s]+@[^@\s]+\.[^@\s]+$/;

// Problems of a draft, keyed as the server keys them (name, wait, conditions.<index from 0>, actions), so the form
// shows one way whichever found them. conditions are about a condition's value, checks about what it checks (its
// select); conditionsNote is about the list as a whole (conditions, match).
export interface Problems {
  name?: string; wait?: string; waitState?: string; trigger?: string; conditions: Record<number, string>; checks?: Record<number, string>;
  conditionsNote?: string; actions?: string; form?: string; stale?: boolean;
}
// kindProblems are what a rule after a wait cannot hold, shown as soon as they appear (switching an arrival rule's
// draft to after a wait): Sent to, and a tenth condition.
export function kindProblems(draft: RuleDraft): Problems {
  const conditions: Record<number, string> = {};
  const checks: Record<number, string> = {};
  if (draft.trigger === 'time') {
    draft.conditions.forEach((condition, index) => {
      if (condition.field === 'to') checks[index] = m.noSentTo;
      else if (index >= maxTimeConditions) conditions[index] = m.tooManyTime;
    });
  }
  return { conditions, checks };
}
export function checkDraft(draft: RuleDraft): Problems {
  const problems = kindProblems(draft);
  if (!draft.name.trim()) problems.name = m.nameRequired;
  if (draft.trigger === 'time') {
    const hours = draft.waitHours.trim();
    if (!hours) problems.wait = m.hoursRequired;
    else if (!/^\d+$/.test(hours) || Number(hours) < 1 || Number(hours) > maxHours) problems.wait = m.hoursInvalid;
  }
  draft.conditions.forEach((condition, index) => {
    if (problems.checks?.[index] || problems.conditions[index]) return;
    const value = condition.value.trim();
    if (condition.field === 'from_domain') problems.conditions[index] = !value ? m.domainRequired : domain.test(value) ? '' : m.domainInvalid;
    else if (condition.field === 'from' || condition.field === 'to') problems.conditions[index] = !value ? m.addressRequired : address.test(value) ? '' : m.addressInvalid;
    else problems.conditions[index] = value ? '' : m.wordsRequired;
    if (!problems.conditions[index]) delete problems.conditions[index];
  });
  if (!draft.assigneeId && draft.tagIds.length === 0 && !draft.priority && !draft.status) problems.actions = m.actionRequired;
  return problems;
}
const count = (problems: Problems) => [problems.name, problems.wait, problems.waitState, problems.trigger, problems.conditionsNote, problems.actions].filter(Boolean).length
  + Object.keys(problems.conditions).length + Object.keys(problems.checks ?? {}).length;

// refusedProblems reads what the server refused into the form's problems: a field it names goes to that field, a
// conflict to the top of the form.
export function refusedProblems(error: unknown, name: string): Problems {
  const checks: Record<number, string> = {};
  const problems: Problems = { conditions: {}, checks };
  if (error instanceof ChangedElsewhereError) return { ...problems, form: m.stale, stale: true };
  if (error instanceof ConflictError && error.detail?.code === 'rule_name_taken') return { ...problems, name: m.nameTaken(name) };
  if (error instanceof ConflictError && error.detail?.code === 'rule_limit') return { ...problems, form: m.limit };
  const fieldsRefused = error instanceof InvalidRequestError ? error.detail?.fields as Record<string, unknown> | undefined : undefined;
  if (fieldsRefused && typeof fieldsRefused === 'object') {
    for (const [key, value] of Object.entries(fieldsRefused)) {
      const text = typeof value === 'string' ? value : m.actionFailed;
      const condition = /^conditions\.(\d+)\.(\w+)/.exec(key);
      if (key === 'name') problems.name = text;
      else if (key === 'wait' || key === 'wait.hours') problems.wait = text;
      else if (key === 'wait.state') problems.waitState = text;
      else if (key === 'trigger') problems.trigger = text;
      else if (key === 'conditions' || key === 'match') problems.conditionsNote = text;
      else if (condition && condition[2] === 'field') checks[Number(condition[1])] = text;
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
  // trigger is the kind a new rule starts as; preset says it came from a group's own button (the kind is picked, so
  // the focus goes to Name), otherwise the focus goes to Runs.
  trigger?: Trigger;
  preset?: boolean;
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
export function RuleEditor({ rule, trigger = 'arrival', preset = false, agents, tags, onSave, onClose, onReload }: EditorProps) {
  const [saved, setSaved] = useState<RuleDraft>(() => (rule ? draftOf(rule) : emptyDraft(trigger)));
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
  // A new rule opens on Name when its kind was picked, on Runs otherwise. After the sheet takes the focus itself.
  const opensOnName = !rule && preset;
  const opensOnRuns = !rule && !preset;
  useEffect(() => {
    if (!opensOnName && !opensOnRuns) return undefined;
    const timer = window.setTimeout(() => form.current?.querySelector<HTMLElement>(opensOnName ? '[data-rule-name]' : '[data-runs] input:checked')?.focus());
    return () => window.clearTimeout(timer);
  }, [opensOnName, opensOnRuns]);
  // A field just added takes the focus: a new condition its select; with the last condition removed, Add condition.
  const [focusCondition, setFocusCondition] = useState<number>();
  useEffect(() => {
    if (focusCondition === undefined) return;
    (form.current?.querySelector<HTMLElement>(`[data-condition="${focusCondition}"]`) ?? form.current?.querySelector<HTMLElement>('.rule-add'))?.focus();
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
      const checks = condition === 'all' ? {} : { ...current.checks };
      if (typeof condition === 'number') { delete conditions[condition]; delete checks[condition]; }
      const actions = ['assigneeId', 'tagIds', 'priority', 'status'].some((key) => key in change);
      const list = condition !== undefined || 'match' in change || 'trigger' in change;
      return { ...current, conditions, checks, name: 'name' in change ? undefined : current.name, actions: actions ? undefined : current.actions,
        wait: 'waitHours' in change || 'trigger' in change ? undefined : current.wait, waitState: 'waitState' in change || 'trigger' in change ? undefined : current.waitState,
        trigger: 'trigger' in change ? undefined : current.trigger, conditionsNote: list ? undefined : current.conditionsNote, form: current.stale ? current.form : undefined };
    });
  };
  const setCondition = (index: number, change: Partial<ArrivalRuleCondition>) =>
    set({ conditions: draft.conditions.map((condition, at) => (at === index ? { ...condition, ...change } : condition)) }, index);
  const timed = draft.trigger === 'time';
  const most = timed ? maxTimeConditions : maxConditions;
  // An arrival rule keeps one condition (emptied); a rule after a wait may have none.
  const removeCondition = (index: number) => {
    const rest = draft.conditions.filter((_, at) => at !== index);
    set({ conditions: rest.length > 0 || timed ? rest : [{ field: draft.conditions[index]?.field ?? 'subject', value: '' }] }, 'all');
    setFocusCondition(rest.length === 0 && timed ? -1 : Math.max(0, Math.min(index, rest.length - 1)));
  };
  // Switching the kind of a new rule drops nothing typed: an untouched empty condition goes (a rule after a wait needs
  // none) or comes back; a Sent to or a tenth condition stays, marked. A match of any stays in the draft: a rule after
  // a wait is sent as all (inputOf) and a line says so, and switching back finds any again.
  const switchTrigger = (next: Trigger) => {
    if (next === draft.trigger) return;
    if (next === 'time') {
      const untouched = draft.conditions.length === 1 && !draft.conditions[0]?.value.trim();
      set({ trigger: next, conditions: untouched ? [] : draft.conditions });
    } else {
      set({ trigger: next, conditions: draft.conditions.length > 0 ? draft.conditions : [{ field: 'subject', value: '' }] });
    }
  };
  const addCondition = () => {
    if (draft.conditions.length >= most) return;
    set({ conditions: [...draft.conditions, { field: 'subject', value: '' }] }, draft.conditions.length);
    setFocusCondition(draft.conditions.length);
  };
  // What is shown: the form's own checks once a save was tried, kept in step with what is typed, and what the server refused.
  // What a rule after a wait cannot hold shows at once.
  const own = shown ? checkDraft(draft) : kindProblems(draft);
  const visible: Problems = { name: own.name ?? server.name, actions: own.actions ?? server.actions, form: server.form, stale: server.stale,
    wait: own.wait ?? server.wait, waitState: server.waitState, trigger: server.trigger, conditionsNote: server.conditionsNote,
    conditions: { ...server.conditions, ...own.conditions }, checks: { ...server.checks, ...own.checks } };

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
  const status = saving ? m.saving : visible.form || problemCount > 0 ? m.notSaved : rule ? '' : m.addedAtEnd[draft.trigger];
  const conditionsNote = visible.conditionsNote ?? (timed && draft.match === 'any' ? m.allOnTime : undefined);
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
        {rule ? <div className="rule-runs"><span className="rule-runs-head">{m.runs}</span>
          <p className="rule-runs-fixed"><span>{m.kinds[rule.trigger]}</span><LockedReason label={m.runsFixedLabel} text={m.runsFixed} /></p></div>
          : <div className="rule-runs" data-runs>
            <Choice legend={m.runs} value={draft.trigger} onChange={switchTrigger} describedBy={`${ids}-runs`}
              items={[{ value: 'arrival', label: m.kinds.arrival }, { value: 'time', label: m.kinds.time }]} />
            <p id={`${ids}-runs`} className="field-note">{m.runsNote[draft.trigger]}</p>
            {visible.trigger && <p className="field-note error-copy" role="alert">{visible.trigger}</p>}
          </div>}
        <div className={visible.name ? 'field field-bad' : 'field'}>
          <label htmlFor={`${ids}-name`}>{m.name}</label>
          <input id={`${ids}-name`} data-rule-name value={draft.name} maxLength={80} aria-invalid={visible.name ? true : undefined}
            aria-describedby={visible.name ? `${ids}-name-error` : undefined} onChange={(event) => set({ name: event.target.value })} />
          {visible.name && <p id={`${ids}-name-error`} className="field-note error-copy">{visible.name}</p>}
        </div>
        {timed && <fieldset>
          <legend>{m.waitLegend}</legend>
          <div className={visible.wait || visible.waitState ? 'rule-wait field-bad' : 'rule-wait'}>
            <span className="rule-wait-line"><span>{m.waitIs}</span>
              <select aria-label={m.waitIs} value={draft.waitState} aria-invalid={visible.waitState ? true : undefined}
                aria-describedby={visible.waitState ? `${ids}-wait-state` : undefined} onChange={(event) => set({ waitState: event.target.value as RuleWaitState })}>
                {ruleWaitStates.map((state) => <option key={state} value={state}>{m.stateLabels[state]}</option>)}
              </select></span>
            <span className="rule-wait-line"><span>{m.waitFor}</span>
              <input className="rule-hours" type="text" inputMode="numeric" aria-label={m.waitHoursLabel} value={draft.waitHours} maxLength={6}
                aria-invalid={visible.wait ? true : undefined} aria-describedby={visible.wait ? `${ids}-wait` : undefined}
                onChange={(event) => set({ waitHours: event.target.value })} />
              <span>{m.waitHours}</span></span>
          </div>
          {visible.waitState && <p id={`${ids}-wait-state`} className="field-note error-copy">{visible.waitState}</p>}
          {visible.wait && <p id={`${ids}-wait`} className="field-note error-copy">{visible.wait}</p>}
          <p className="field-note rule-wait-note"><span>{m.waitNote}</span><HelpTip label={m.waitTipLabel} text={m.waitTip} /></p>
        </fieldset>}
        <fieldset aria-describedby={conditionsNote ? `${ids}-conds` : undefined}>
          {timed ? <legend>{m.timeCondsLegend} <span className="legend-optional">{m.optional}</span> <HelpTip label={m.conditionsLabel} text={m.timeConditionsTip} /></legend>
            : <legend>{m.whenLegend}</legend>}
          {conditionsNote && <p id={`${ids}-conds`} className={visible.conditionsNote ? 'field-note error-copy' : 'field-note'} data-quiet={visible.conditionsNote ? undefined : 'state'}>{conditionsNote}</p>}
          {!timed && <div className="rule-match"><span>{m.matchesPrefix}</span>
            <Choice legend={m.matchLegend} hideLegend value={draft.match} onChange={(match) => set({ match })}
              items={[{ value: 'all', label: m.all }, { value: 'any', label: m.any }]} />
            <span>{m.matchesSuffix}</span>
            <HelpTip label={m.conditionsLabel} text={m.conditionsTip} />
          </div>}
          <ol className="rule-conds">
            {draft.conditions.map((condition, index) => {
              // The check (the select) is at fault for Sent to on a rule after a wait; the value otherwise.
              const check = visible.checks?.[index];
              const value = check ? undefined : visible.conditions[index];
              const n = index + 1;
              return [
                index > 0 && <li key={`join-${index}`} className="rule-cond-join" aria-hidden="true">{draft.match === 'any' && !timed ? m.or : m.and}</li>,
                <li key={`condition-${index}`} className={value ? 'rule-cond field-bad' : 'rule-cond'}>
                  <select data-condition={index} aria-label={m.conditionField(n)} value={condition.field} aria-invalid={check ? true : undefined}
                    aria-describedby={check ? `${ids}-c${index}` : undefined} onChange={(event) => setCondition(index, { field: event.target.value as Field })}>
                    {fields.filter((field) => !timed || field !== 'to' || condition.field === 'to').map((field) => <option key={field} value={field}>{m.fieldLabels[field]}</option>)}
                  </select>
                  <input className="field-value" aria-label={m.conditionValue(n)} value={condition.value} maxLength={200} placeholder={m.placeholders[condition.field]}
                    aria-invalid={value ? true : undefined} aria-describedby={value ? `${ids}-c${index}` : undefined}
                    onChange={(event) => setCondition(index, { value: event.target.value })} />
                  <button type="button" className="icon-button" aria-label={m.removeCondition(n)} data-tip={m.remove} onClick={() => removeCondition(index)}><XIcon /></button>
                  {(check ?? value) && <p id={`${ids}-c${index}`} className="field-note error-copy">{check ?? value}</p>}
                </li>,
              ];
            })}
          </ol>
          {draft.conditions.length >= most ? <p className="field-note" data-quiet="state">{timed ? m.timeConditionsFull : m.conditionsFull}</p>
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
// place and total count the rules of its own kind.
export function RuleView({ rule, place, total, onClose }: { rule: ArrivalRule; place: number; total: number; onClose: () => void }) {
  const lines = ruleLines(rule);
  const timed = rule.trigger === 'time';
  return (
    <Sheet title={rule.name} closeLabel={m.close} onClose={onClose}
      footer={<><span className="heading-with-tip"><span>{m.adminsOnly}</span><LockedReason label={m.adminsOnlyLabel} text={m.adminsOnlyTip} /></span>
        <button type="button" onClick={onClose}>{m.close}</button></>}>
      <dl className="rule-view">
        <div><dt>{m.name}</dt><dd>{rule.name}</dd></div>
        <div><dt>{m.runs}</dt><dd>{m.kinds[rule.trigger]}</dd></div>
        <div><dt>{timed ? m.waitLegend : m.viewWhen(rule.match)}</dt><dd>{lines.conditions.map((line, index) => <span key={index}>{index > 0 && <br />}{line}</span>)}</dd></div>
        <div><dt>{m.thenLegend}</dt><dd>{lines.actions.length === 0 ? m.nothing : lines.actions.map((line, index) => <span key={index}>{index > 0 && <br />}{line}</span>)}</dd></div>
        <div><dt>{m.state}</dt><dd>{(timed ? m.timeStateLine : m.stateLine)(rule.enabled, place, total, rule.matched_count)}</dd></div>
      </dl>
    </Sheet>
  );
}
