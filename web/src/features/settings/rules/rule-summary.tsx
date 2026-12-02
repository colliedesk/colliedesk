import { Fragment } from 'react';
import type { ReactNode } from 'react';
import type { ArrivalRule } from '../../../api/arrival-rules';
import { messages } from '../../../messages';
import { ruleMessages as m } from './rule-messages';

type Priority = NonNullable<ArrivalRule['actions']['priority']>;

// The mark before a priority, as Details shows it: up for the two that press, a dash for normal, down for low.
export const priorityMark: Record<Priority, string> = { urgent: '↑', high: '↑', normal: '–', low: '↓' };
// Arrows join their word with a no-break space, so a line never ends on an arrow.
export const priorityText = (priority: Priority, marked = priority === 'urgent' || priority === 'high') =>
  (marked ? `${priorityMark[priority]} ${messages.priorities[priority]}` : messages.priorities[priority]);

interface Part { verb: string; value: string; urgent?: boolean }

function conditionParts(rule: Pick<ArrivalRule, 'conditions'>): Part[] {
  return rule.conditions.map((condition) => ({ verb: m.conditionWords[condition.field], value: condition.value }));
}

// The actions one value each come first, the tags (long, up to 10) last: a clamped line loses only tags.
function actionParts(rule: Pick<ArrivalRule, 'actions'>): Part[] {
  const { assignee, priority, status, tags } = rule.actions;
  const parts: Part[] = [];
  if (assignee) parts.push({ verb: m.assign, value: assignee.name });
  if (priority) parts.push({ verb: `${m.priority} `, value: priorityText(priority), urgent: priority === 'urgent' });
  if (status) parts.push({ verb: m.status, value: messages.statuses[status] });
  if (tags.length > 0) parts.push({ verb: m.add, value: tags.map((tag) => tag.name).join(', ') });
  return parts;
}

const plainPart = (part: Part) => `${part.verb.trimEnd()} ${part.value}`;

// ruleSummary says a rule as two sentences: When (its conditions, joined by and or or) and Then (what it does). The
// words that join are grey and the values the person set are ink; text is the same, plain, for a line of the trash.
export function ruleSummary(rule: Pick<ArrivalRule, 'conditions' | 'actions' | 'match'>) {
  const joiner = rule.match === 'any' ? m.or : m.and;
  const conditions = conditionParts(rule);
  const actions = actionParts(rule);
  const when: ReactNode = <>{m.when} {conditions.map((part, index) => <Fragment key={index}>
    {index > 0 && <span className="rule-then"> {joiner} </span>}{part.verb} <b>{part.value}</b></Fragment>)}</>;
  const then: ReactNode = <>{m.then} {actions.length === 0 ? <b>{m.nothing}</b> : actions.map((part, index) => <Fragment key={index}>
    {index > 0 && ', '}{part.verb.endsWith(' ') ? part.verb : `${part.verb} `}<b className={part.urgent ? 'prio-urgent' : undefined}>{part.value}</b></Fragment>)}</>;
  const whenText = `${m.when} ${conditions.map(plainPart).join(` ${joiner} `)}`;
  const thenText = `${m.then} ${actions.length === 0 ? m.nothing : actions.map(plainPart).join(', ')}`;
  return { when, then, whenText, thenText };
}

// The read-only view says each condition and each action on a line of its own, starting with a capital.
const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
export function ruleLines(rule: Pick<ArrivalRule, 'conditions' | 'actions'>) {
  return { conditions: conditionParts(rule).map((part) => capital(plainPart(part))), actions: actionParts(rule).map((part) => capital(plainPart(part))) };
}
