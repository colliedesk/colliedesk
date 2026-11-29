import { useEffect, useId, useRef, useState } from 'react';
import type { FormEvent, RefObject } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { InvalidRequestError } from '../../api/client';
import type { OnboardingAnswers, SetupProgress } from '../../api/schemas';
import { setupPlanApi } from '../../api/setup-plan';
import { Choice } from '../../ui/choice';
import { aboutMessages as m, questions } from './setup-plan-messages';
import type { Question } from './setup-plan-messages';
import { FlowActions } from './setup-flow-actions';
import { FlowSegments } from './setup-flow-frame';
import './setup-plan.css';

type Answer = number | string | null;
const field: Record<Question, keyof Omit<OnboardingAnswers, 'answered_at'>> = {
  agents: 'agent_count', tool: 'current_tool', tickets: 'tickets_per_month', renewal: 'renewal_month', pain: 'pain',
};
const months = Array.from({ length: 12 }, (_, index) => new Date(Date.UTC(2026, index, 1)).toLocaleString('en-US', { month: 'long', timeZone: 'UTC' }));

// renewalMonth is the next time a month comes round, from this month in the person's timezone: "YYYY-MM".
export function renewalMonth(month: number, timezone: string, now = new Date()): string {
  const [year, current] = new Intl.DateTimeFormat('en-CA', { timeZone: timezone, year: 'numeric', month: '2-digit' }).format(now).split('-').map(Number);
  return `${month < current ? year + 1 : year}-${String(month).padStart(2, '0')}`;
}
const monthWords = (value: string) => {
  const [year, month] = value.split('-').map(Number);
  return `${months[month - 1]} ${year}`;
};

const answerOf = (answers: OnboardingAnswers, question: Question): Answer => answers[field[question]];

interface AboutTeamProps {
  question: Question;
  progress: SetupProgress;
  timezone: string;
  // edit: opened from the plan's Edit answers; Back of the first question and the last one return to the plan.
  edit: boolean;
  navigate: (href: string, replace?: boolean) => void;
  heading: RefObject<HTMLHeadingElement | null>;
}

// AboutTeam is /setup/about/<question>: five questions, one a screen, each one skippable, then the plan. Continue
// saves the answer (PATCH /api/v1/workspace/onboarding); Skip clears one given before; Skip all goes to the plan.
export function AboutTeam({ question, progress, timezone, edit, navigate, heading }: AboutTeamProps) {
  const client = useQueryClient();
  const at = questions.indexOf(question);
  const saved = answerOf(progress.answers, question);
  const [value, setValue] = useState<Answer>(saved);
  const [text, setText] = useState(question === 'agents' && saved !== null ? String(saved) : '');
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const [invalid, setInvalid] = useState<string>();
  const number = useRef<HTMLInputElement>(null);
  const missingID = useId();
  const numberID = useId();
  const suffix = edit ? '?edit=1' : '';
  const nextHref = at < questions.length - 1 ? `/setup/about/${questions[at + 1]}${suffix}` : '/setup';
  const backHref = at > 0 ? `/setup/about/${questions[at - 1]}${suffix}` : edit ? '/setup' : undefined;
  useEffect(() => { if (invalid) number.current?.focus(); }, [invalid]);

  const save = (answer: Answer, then: string) => {
    setSaving(true);
    setFailed(false);
    setInvalid(undefined);
    setupPlanApi.setAnswers({ [field[question]]: answer }).then(() => client.invalidateQueries({ queryKey: ['setup'] }).then(() => navigate(then)), (error: unknown) => {
      const fields = error instanceof InvalidRequestError ? (error.detail?.fields as Record<string, unknown> | undefined) : undefined;
      const refusal = fields?.[field[question]];
      if (refusal !== undefined) setInvalid(question === 'agents' ? m.numberInvalid : String(refusal));
      else setFailed(true);
    }).finally(() => setSaving(false));
  };
  const submit = (event?: FormEvent) => {
    event?.preventDefault();
    if (saving || value === null) return;
    if (question === 'agents' && (!Number.isInteger(value) || (value as number) < 1 || (value as number) > 1000)) { setInvalid(m.numberInvalid); return; }
    if (value === saved && !failed) { navigate(nextHref); return; }
    save(value, nextHref);
  };
  const skip = () => { if (saved === null) navigate(nextHref); else save(null, nextHref); };
  // Skip all records that the questions were seen, so the welcome email does not wait for them.
  const skipAll = () => {
    if (saving) return;
    setupPlanApi.setAnswers({}).catch(() => undefined).finally(() => { void client.invalidateQueries({ queryKey: ['setup'] }); navigate('/setup'); });
  };

  const radios = (options: Record<string, string>) => <fieldset aria-labelledby={`${missingID}-title`}>
    {Object.entries(options).map(([option, label]) => <label key={option} className="check-row"><input type="radio" name={`about-${question}`} checked={value === option}
      onChange={() => setValue(option)} /><span>{label}</span></label>)}
  </fieldset>;
  const size = typeof value === 'number' ? m.sizes.find((item) => value >= item.value && value <= item.max)?.label ?? '' : '';
  const control = question === 'agents' ? <>
    <Choice legend={m.teamSize} hideLegend items={m.sizes.map((item) => ({ value: item.label, label: item.label }))} value={size}
      onChange={(label) => { const pick = m.sizes.find((item) => item.label === label)!; setValue(pick.value); setText(String(pick.value)); setInvalid(undefined); }} />
    <div className={`field about-number${invalid ? ' field-bad' : ''}`}><label htmlFor={numberID}>{m.people}</label>
      <input id={numberID} ref={number} type="number" inputMode="numeric" min={1} max={1000} value={text} aria-invalid={invalid ? true : undefined}
        aria-describedby={invalid ? `${numberID}-error` : undefined}
        onChange={(event) => { setText(event.target.value); setInvalid(undefined); setValue(event.target.value === '' ? null : Number(event.target.value)); }} />
      {invalid && <small id={`${numberID}-error`} className="field-note error-copy">{invalid}</small>}
    </div>
  </> : question === 'tool' ? radios(m.tools)
    : question === 'tickets' ? <Choice legend={m.ticketsLegend} hideLegend items={Object.entries(m.tickets).map(([option, label]) => ({ value: option, label }))}
      value={typeof value === 'string' ? value : ''} onChange={setValue} />
    : question === 'renewal' ? <div className="field"><label htmlFor={numberID}>{m.month}</label>
      <select id={numberID} value={typeof value === 'string' ? String(Number(value.slice(5, 7))) : ''} onChange={(event) => setValue(renewalMonth(Number(event.target.value), timezone))}>
        <option value="" disabled>{m.chooseMonth}</option>
        {months.map((name, index) => <option key={name} value={index + 1}>{name}</option>)}
      </select>
      {typeof value === 'string' && <span className="about-value" data-quiet="value">{m.renews(monthWords(value))}</span>}
    </div>
    : radios(m.pains);
  const last = at === questions.length - 1;
  const label = failed ? m.tryAgain : saving ? m.saving : last ? (edit ? m.backToPlan : m.seePlan) : m.continue;
  return <form className="about-team" onSubmit={submit} noValidate>
    <div className="about-progress-row">
      <div className="setup-flow-progress" role="progressbar" aria-label={m.progressLabel} aria-valuemin={1} aria-valuemax={questions.length} aria-valuenow={at + 1}
        aria-valuetext={m.questionOf(at + 1, questions.length)}>
        <FlowSegments count={questions.length} current={at} done={(index) => answerOf(progress.answers, questions[index]) !== null} />
        <span>{m.questionOf(at + 1, questions.length)}</span>
      </div>
      <button type="button" className="link-action" onClick={skipAll}>{m.skipAll}</button>
    </div>
    <div className="setup-flow-title"><h1 id={`${missingID}-title`} ref={heading} tabIndex={-1}>{m.title[question]}</h1><p className="setup-flow-lead">{m.lead[question]}</p></div>
    <div className="about-control">{control}</div>
    <FlowActions back={backHref} later={undefined} laterAction={<button type="button" className="link-action setup-flow-later" disabled={saving} onClick={skip}>{m.skip}</button>}
      missing={value === null ? { id: missingID, text: m.missing } : undefined}
      primary={<button type="submit" className="primary-action" disabled={value === null || saving} aria-busy={saving || undefined}
        aria-describedby={value === null ? missingID : undefined}>{saving && <span className="spinner" aria-hidden="true" />}{label}</button>} />
    {failed && <p role="alert" className="error-copy">{m.failed}</p>}
  </form>;
}
