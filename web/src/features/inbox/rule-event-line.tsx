import type { Generated } from '../../api/schemas';
import { formatDate, stampTitle, zoneSuffix } from '../../lib/format-date';
import { messages } from '../../messages';
import { RuleIcon, TriangleAlertIcon } from '../../ui/icons';
import './rule-event-line.css';

// The timeline's line for a rule that ran: an arrival rule as the customer opened the conversation (#103), or a rule
// after a wait (#867), which says its wait. It is a chunk of its own (rule-events.tsx), loaded only by a conversation a
// rule ran on: the first bundle carries none of it.

type RuleRun = Generated<'ArrivalRuleRun'>;
const m = {
  rule: 'Rule',
  assigned: (name: string) => `assigned ${name}`,
  added: (tags: string) => `added ${tags}`,
  set: (what: string) => `set ${what}`,
  priority: (priority: string) => `priority ${priority}`,
  status: (status: string) => `status ${status}`,
  movedToSpam: 'moved it to Spam',
  nothing: 'matched and changed nothing',
  failed: 'failed and was skipped',
  // after 24 h waiting on the team
  wait: (hours: number, state: string) => `after ${hours.toLocaleString('en')} h ${state}`,
  states: { waiting_on_team: 'waiting on the team', pending: 'in Pending', open_unassigned: 'open and unassigned' } as Record<string, string>,
  skippedAssign: (name: string) => `Skipped: assign to ${name}, who is deactivated`,
  putIn: (group: string) => `put it in ${group}`,
  unassigned: (name: string) => `unassigned ${name}`,
  skippedGroup: (name: string) => `Skipped: put in ${name}, which is archived`,
};
const words = new Intl.ListFormat('en-GB', { style: 'long', type: 'conjunction' });

// ruleDid says what a rule that matched changed, in the words of the line: "assigned Ana, added billing and vip, set
// priority High and status Pending". A status of Spam reads "moved it to Spam". An action this app does not know is left out.
export function ruleDid(run: RuleRun): string {
  const parts: string[] = [];
  let priority: string | undefined;
  let status: string | undefined;
  let spam = false;
  for (const item of run.applied) {
    if (item.action === 'group' && item.group) parts.push(m.putIn(item.group.name));
    else if (item.action === 'unassign' && item.agent) parts.push(m.unassigned(item.agent.name));
    else if (item.action === 'assign' && item.agent) parts.push(m.assigned(item.agent.name));
    else if (item.action === 'add_tags' && item.tags?.length) parts.push(m.added(words.format(item.tags.map((tag) => tag.name))));
    else if (item.action === 'priority' && item.priority) priority = messages.priorities[item.priority];
    else if (item.action === 'status' && item.status) { if (item.status === 'spam') spam = true; else status = messages.statuses[item.status]; }
  }
  const set = [priority && m.priority(priority), status && m.status(status)].filter((part): part is string => Boolean(part));
  if (set.length > 0) parts.push(m.set(words.format(set)));
  if (spam) parts.push(m.movedToSpam);
  return parts.length > 0 ? parts.join(', ') : m.nothing;
}

// RuleEvent is the timeline's line for one rule that ran. The rule's name is the one it had then; it links to the rule
// in Settings for someone who reads rules, while the rule is still there. A rule after a wait says the wait it acted on:
// "Rule Escalate after 24 h waiting on the team: assigned Ana"; failed, "… waiting on the team failed and was skipped".
export function RuleEvent({ run, timezone, linkRules }: { run: RuleRun; timezone: string; linkRules: boolean }) {
  const name = linkRules && run.rule_id
    ? <a href={`/settings/rules?rule=${encodeURIComponent(run.rule_id)}`}>{run.name}</a>
    : <span className="rule-event-name">{run.name}</span>;
  const skipped = run.outcome === 'applied' ? run.skipped.filter((item) => item.reason === 'agent_inactive' || item.reason === 'group_archived') : [];
  return <p className="status-event rule-event"><RuleIcon />
    <span>{m.rule} {name} {run.wait && `${m.wait(run.wait.hours, m.states[run.wait.state] ?? '')}${run.outcome === 'failed' ? ' ' : ': '}`}{run.outcome === 'failed' ? m.failed : ruleDid(run)}</span>
    <time dateTime={run.at} title={stampTitle(run.at, timezone)}>{formatDate(run.at, timezone)}{zoneSuffix(run.at, timezone)}</time>
    {skipped.map((item, index) => <span key={index} className="rule-event-sub"><TriangleAlertIcon />{item.reason === 'group_archived' ? m.skippedGroup(item.group?.name ?? '') : m.skippedAssign(item.agent?.name ?? messages.someone)}</span>)}
  </p>;
}
