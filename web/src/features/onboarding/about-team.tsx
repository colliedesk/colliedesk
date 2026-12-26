import { useId, useRef, useState } from 'react';
import type { FormEvent, RefObject } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { InvalidRequestError } from '../../api/client';
import type { OnboardingAnswers, SetupProgress } from '../../api/schemas';
import { setupPlanApi } from '../../api/setup-plan';
import { Choice } from '../../ui/choice';
import { aboutMessages as m } from './setup-plan-messages';
import { TeamAnswerFields, changedAnswers, edited, planningAnswers } from './team-answer-fields';
import type { AnswerEdits } from './team-answer-fields';
import { FlowActions } from './setup-flow-actions';
import './setup-plan.css';

interface AboutTeamProps {
  progress: Pick<SetupProgress, 'answers'>;
  // edit: opened from the plan's Edit answers; Back returns to the plan.
  edit: boolean;
  timezone: string;
  navigate: (href: string, replace?: boolean) => void;
  heading: RefObject<HTMLHeadingElement | null>;
}

type Tool = NonNullable<OnboardingAnswers['current_tool']>;
const tools = Object.entries(m.tools) as [Tool, string][];

// AboutTeam is /setup/about/agents: the two answers that shape the plan (the invites, the import), on one screen that can be
// skipped. The tickets, the renewal month and what hurts most are asked where they are of use, Move my data for me;
// Edit answers shows those that were answered.
export function AboutTeam({ progress, edit, timezone, navigate, heading }: AboutTeamProps) {
  const client = useQueryClient();
  const saved = progress.answers;
  const [edits, setEdits] = useState<AnswerEdits>({});
  const change = (made: AnswerEdits) => setEdits({ ...edits, ...made });
  const { agent_count: count, current_tool: tool, ...rest } = edited(saved, edits);
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const [invalid, setInvalid] = useState(false);
  const number = useRef<HTMLInputElement>(null);
  const id = useId();
  const nothing = count === null && tool === null;
  const waiting = nothing && !edit;

  const refuseNumber = () => { setInvalid(true); number.current?.focus(); };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (saving || waiting) return;
    // Text that is no number ("2-3") reads as empty; the browser says so in badInput.
    if (number.current?.validity.badInput || (count !== null && (!Number.isInteger(count) || count < 1 || count > 1000))) { refuseNumber(); return; }
    const changed = changedAnswers(saved, edits);
    if (Object.keys(changed).length === 0) { navigate('/setup'); return; }
    setSaving(true);
    setFailed(false);
    setInvalid(false);
    setupPlanApi.setAnswers(changed).then(() => client.invalidateQueries({ queryKey: ['setup'] }).then(() => navigate('/setup')), (error: unknown) => {
      const fields = error instanceof InvalidRequestError ? (error.detail?.fields as Record<string, unknown> | undefined) : undefined;
      if (fields?.agent_count !== undefined) refuseNumber();
      else setFailed(true);
    }).finally(() => setSaving(false));
  };
  // Skip records that the questions were seen, so the welcome email does not wait for them.
  const skip = () => {
    if (saving) return;
    setupPlanApi.setAnswers({}).catch(() => undefined).finally(() => { void client.invalidateQueries({ queryKey: ['setup'] }); navigate('/setup'); });
  };

  const size = count === null ? '' : m.sizes.find((item) => count >= item.value && count <= item.max)?.label ?? '';
  const label = failed ? m.tryAgain : saving ? m.saving : edit ? m.save : m.seePlan;
  return <form className="about-team" onSubmit={submit} noValidate>
    <div className="setup-flow-title"><h1 ref={heading} tabIndex={-1}>{m.title}</h1><p className="setup-flow-lead">{m.lead}</p></div>
    <div className="about-control">
      <fieldset><legend className="about-question">{m.people}</legend>
        <Choice legend={m.teamSize} hideLegend items={m.sizes.map((item) => ({ value: item.label, label: item.label }))} value={size}
          onChange={(picked) => { change({ agent_count: m.sizes.find((item) => item.label === picked)!.value }); setInvalid(false); }} />
        <div className={`field about-number${invalid ? ' field-bad' : ''}`}><label htmlFor={`${id}-people`}>{m.number}</label>
          <input id={`${id}-people`} ref={number} type="number" inputMode="numeric" min={1} max={1000} value={count ?? ''} aria-invalid={invalid || undefined}
            aria-describedby={invalid ? `${id}-error` : undefined} onChange={(event) => { change({ agent_count: event.target.value === '' ? null : Number(event.target.value) }); setInvalid(false); }} />
          {invalid && <small id={`${id}-error`} className="field-note error-copy">{m.numberInvalid}</small>}
        </div>
      </fieldset>
      <fieldset><legend className="about-question">{m.tool}</legend>
        {tools.map(([option, name]) => <label key={option} className="check-row"><input type="radio" name={`${id}-tool`} checked={tool === option}
          onChange={() => change({ current_tool: option })} /><span>{name}</span></label>)}
        {edit && <label className="check-row"><input type="radio" name={`${id}-tool`} checked={tool === null} onChange={() => change({ current_tool: null })} /><span>{m.noAnswer}</span></label>}
      </fieldset>
      {/* Answers given in Move my data for me: here they can still be changed and cleared. */}
      {edit && <TeamAnswerFields id={id} shown={planningAnswers.filter((key) => saved[key] !== null)} answers={rest} timezone={timezone} disabled={saving} onChange={change} />}
    </div>
    <FlowActions back={edit ? '/setup' : undefined}
      laterAction={edit ? undefined : <button type="button" className="link-action setup-flow-later" disabled={saving} onClick={skip}>{m.skip}</button>}
      missing={waiting ? { id: `${id}-missing`, text: m.missing } : undefined}
      primary={<button type="submit" className="primary-action" disabled={waiting || saving} aria-busy={saving || undefined}
        aria-describedby={waiting ? `${id}-missing` : undefined}>{saving && <span className="spinner" aria-hidden="true" />}{label}</button>} />
    {failed && <p role="alert" className="error-copy">{edit ? m.failedEdit : m.failed}</p>}
  </form>;
}
