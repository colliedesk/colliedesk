import { useId, useRef, useState } from 'react';
import type { FormEvent, RefObject } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { InvalidRequestError } from '../../api/client';
import type { OnboardingAnswers, SetupProgress } from '../../api/schemas';
import { setupPlanApi } from '../../api/setup-plan';
import { Choice } from '../../ui/choice';
import { aboutMessages as m } from './setup-plan-messages';
import { FlowActions } from './setup-flow-actions';
import './setup-plan.css';

interface AboutTeamProps {
  progress: Pick<SetupProgress, 'answers'>;
  // edit: opened from the plan's Edit answers; Back returns to the plan.
  edit: boolean;
  navigate: (href: string, replace?: boolean) => void;
  heading: RefObject<HTMLHeadingElement | null>;
}

type Tool = NonNullable<OnboardingAnswers['current_tool']>;
const tools = Object.entries(m.tools) as [Tool, string][];

// AboutTeam is /setup/about/agents: the two answers that shape the plan (the invites, the import), on one screen that can be
// skipped. The tickets, the renewal month and what hurts most are asked where they are of use: Move my data for me.
export function AboutTeam({ progress, edit, navigate, heading }: AboutTeamProps) {
  const client = useQueryClient();
  const saved = progress.answers;
  const [people, setPeople] = useState(saved.agent_count === null ? '' : String(saved.agent_count));
  const [tool, setTool] = useState<Tool | null>(saved.current_tool);
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const [invalid, setInvalid] = useState(false);
  const number = useRef<HTMLInputElement>(null);
  const id = useId();
  const count = people === '' ? null : Number(people);
  const nothing = count === null && tool === null;
  const waiting = nothing && !edit;

  const refuseNumber = () => { setInvalid(true); number.current?.focus(); };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (saving || waiting) return;
    if (count !== null && (!Number.isInteger(count) || count < 1 || count > 1000)) { refuseNumber(); return; }
    const changed = { ...(count !== saved.agent_count ? { agent_count: count } : {}), ...(tool !== saved.current_tool ? { current_tool: tool } : {}) };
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
          onChange={(picked) => { setPeople(String(m.sizes.find((item) => item.label === picked)!.value)); setInvalid(false); }} />
        <div className={`field about-number${invalid ? ' field-bad' : ''}`}><label htmlFor={`${id}-people`}>{m.number}</label>
          <input id={`${id}-people`} ref={number} type="number" inputMode="numeric" min={1} max={1000} value={people} aria-invalid={invalid || undefined}
            aria-describedby={invalid ? `${id}-error` : undefined} onChange={(event) => { setPeople(event.target.value); setInvalid(false); }} />
          {invalid && <small id={`${id}-error`} className="field-note error-copy">{m.numberInvalid}</small>}
        </div>
      </fieldset>
      <fieldset><legend className="about-question">{m.tool}</legend>
        {tools.map(([option, name]) => <label key={option} className="check-row"><input type="radio" name={`${id}-tool`} checked={tool === option}
          onChange={() => setTool(option)} /><span>{name}</span></label>)}
      </fieldset>
    </div>
    <FlowActions back={edit ? '/setup' : undefined}
      laterAction={edit ? undefined : <button type="button" className="link-action setup-flow-later" disabled={saving} onClick={skip}>{m.skip}</button>}
      missing={waiting ? { id: `${id}-missing`, text: m.missing } : undefined}
      primary={<button type="submit" className="primary-action" disabled={waiting || saving} aria-busy={saving || undefined}
        aria-describedby={waiting ? `${id}-missing` : undefined}>{saving && <span className="spinner" aria-hidden="true" />}{label}</button>} />
    {failed && <p role="alert" className="error-copy">{edit ? m.failedEdit : m.failed}</p>}
  </form>;
}
