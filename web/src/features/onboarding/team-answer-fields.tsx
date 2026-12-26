import type { OnboardingAnswers } from '../../api/schemas';
import { months, renewalMonth } from './renewal-month';
import { aboutMessages, moveMessages as m } from './setup-plan-messages';

// The answers about the team, as a person edits them: only what they touched, over what is saved. An answer that
// arrives from elsewhere (an AI agent, another admin, the poll) shows, and is never sent back as a change.
export type AnswerEdits = Partial<Omit<OnboardingAnswers, 'answered_at'>>;
export const edited = (saved: OnboardingAnswers, edits: AnswerEdits) => ({ ...saved, ...edits });
export const changedAnswers = (saved: OnboardingAnswers, edits: AnswerEdits): AnswerEdits =>
  Object.fromEntries((Object.keys(edits) as (keyof AnswerEdits)[]).filter((key) => edits[key] !== saved[key]).map((key) => [key, edits[key]]));

export type PlanningAnswer = 'tickets_per_month' | 'renewal_month' | 'pain';
export const planningAnswers: PlanningAnswer[] = ['tickets_per_month', 'renewal_month', 'pain'];
const labels: Record<PlanningAnswer, string> = { tickets_per_month: m.tickets, renewal_month: m.renewal, pain: m.pain };
const options: Record<PlanningAnswer, [string, string][]> = {
  tickets_per_month: Object.entries(aboutMessages.tickets), pain: Object.entries(aboutMessages.pains),
  renewal_month: months.map((name, index) => [String(index + 1), name]),
};

// TeamAnswerFields are the answers that help plan a move, each a select with No answer. The month saved is the next
// time it comes round.
export function TeamAnswerFields({ id, shown, answers, timezone, disabled, onChange }: {
  id: string; shown: PlanningAnswer[]; answers: Pick<OnboardingAnswers, PlanningAnswer>; timezone: string; disabled: boolean; onChange: (edit: AnswerEdits) => void;
}) {
  return shown.map((key) => {
    const saved = answers[key];
    const value = saved && key === 'renewal_month' ? String(Number(saved.slice(5, 7))) : saved ?? '';
    return <div key={key} className="field"><label className="field-label" htmlFor={`${id}-${key}`}>{labels[key]}</label>
      <select id={`${id}-${key}`} value={value} disabled={disabled}
        onChange={(event) => {
          const picked = event.target.value;
          onChange({ [key]: picked === '' ? null : key === 'renewal_month' ? renewalMonth(Number(picked), timezone) : picked } as AnswerEdits);
        }}>
        <option value="">{m.noAnswer}</option>
        {options[key].map(([option, label]) => <option key={option} value={option}>{label}</option>)}
      </select></div>;
  });
}
