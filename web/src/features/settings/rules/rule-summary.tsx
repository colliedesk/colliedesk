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
  const { group, assignee, priority, status, tags } = rule.actions;
  const parts: Part[] = [];
  if (group) parts.push({ verb: m.putIn, value: group.name });
  if (assignee) parts.push({ verb: m.assign, value: assignee.name });
  if (priority) parts.push({ verb: `${m.priority} `, value: priorityText(priority), urgent: priority === 'urgent' });
  if (status) parts.push({ verb: m.status, value: messages.statuses[status] });
  if (tags.length > 0) parts.push({ verb: m.add, value: tags.map((tag) => tag.name).join(', ') });
  return parts;
}

const plainPart = (part: Part) => `${part.verb.trimEnd()} ${part.value}`;

type Summarized = Pick<ArrivalRule, 'conditions' | 'actions' | 'match'> & Partial<Pick<ArrivalRule, 'trigger' | 'wait'>>;
const waitOf = (rule: Summarized) => (rule.trigger === 'time' && rule.wait ? rule.wait : undefined);

// ruleSummary says a rule as two sentences: When (its conditions, joined by and or or; for a rule after a wait, the
// wait first, then its conditions joined by and) and Then (what it does). The words that join are grey and the values
// the person set are ink; text is the same, plain, for a line of the trash.
export function ruleSummary(rule: Summarized) {
  const wait = waitOf(rule);
  const joiner = rule.match === 'any' && !wait ? m.or : m.and;
  const conditions = conditionParts(rule);
  const actions = actionParts(rule);
  const parts = conditions.map((part, index) => <Fragment key={index}>
    {index > 0 && <span className="rule-then"> {joiner} </span>}{part.verb} <b>{part.value}</b></Fragment>);
  const when: ReactNode = wait
    ? <>{m.after} <b>{m.hours(wait.hours)}</b> <b>{m.stateWords[wait.state]}</b>{conditions.length > 0 && <><span className="rule-then">, {m.and} </span>{parts}</>}</>
    : <>{m.when} {parts}</>;
  const then: ReactNode = <>{m.then} {actions.length === 0 ? <b>{m.nothing}</b> : actions.map((part, index) => <Fragment key={index}>
    {index > 0 && ', '}{part.verb.endsWith(' ') ? part.verb : `${part.verb} `}<b className={part.urgent ? 'prio-urgent' : undefined}>{part.value}</b></Fragment>)}</>;
  const waitText = wait && `${m.after} ${m.hours(wait.hours)} ${m.stateWords[wait.state]}`;
  const conditionsText = conditions.map(plainPart).join(` ${joiner} `);
  const whenText = waitText ? (conditions.length > 0 ? `${waitText}, ${m.and} ${conditionsText}` : waitText) : `${m.when} ${conditionsText}`;
  const thenText = `${m.then} ${actions.length === 0 ? m.nothing : actions.map(plainPart).join(', ')}`;
  return { when, then, whenText, thenText };
}

// The read-only view says each condition and each action on a line of its own, starting with a capital; a rule after a
// wait says its wait first, then each condition after "And".
const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
export function ruleLines(rule: Summarized) {
  const wait = waitOf(rule);
  const conditions = conditionParts(rule).map((part) => (wait ? `${capital(m.and)} ${plainPart(part)}` : capital(plainPart(part))));
  return { conditions: wait ? [`${m.after} ${m.hours(wait.hours)} ${m.stateWords[wait.state]}`, ...conditions] : conditions,
    actions: actionParts(rule).map((part) => capital(plainPart(part))) };
}
