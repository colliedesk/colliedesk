import type { Generated, Message } from '../../api/schemas';
import { lazyPart } from '../../ui/lazy-part';

type RuleRun = Generated<'ArrivalRuleRun'>;

// The line itself loads from its own chunk, only on a conversation a rule ran on.
export const ruleEventPart = lazyPart(() => import('./rule-event-line'));

// ruleEventPlaces puts each rule that ran where it ran: before the first message after it, so an arrival rule after the
// customer's message that opened the conversation, a rule after a wait where the wait ended (at the end when none came
// after). Arrival runs and runs after a wait are merged by time; runs at one time keep their order: a failed rule, then
// the one that matched.
export function ruleEventPlaces(items: Message[], runs: RuleRun[] | undefined, waited?: RuleRun[]) {
  const places = new Map<number, RuleRun[]>();
  const all = waited?.length ? [...(runs ?? []), ...waited].sort((a, b) => Date.parse(a.at) - Date.parse(b.at)) : runs ?? [];
  for (const run of all) {
    const next = items.findIndex((item) => Date.parse(item.created_at) > Date.parse(run.at));
    const index = next === -1 ? items.length : next;
    places.set(index, [...(places.get(index) ?? []), run]);
  }
  return places;
}

// RuleEventSlot draws a rule's line from its part, holding the line's height while the part loads, so the timeline
// does not move when it arrives.
export function RuleEventSlot({ run, timezone, linkRules }: { run: RuleRun; timezone: string; linkRules: boolean }) {
  const state = ruleEventPart.use();
  if (state.status === 'ready') return <state.module.RuleEvent run={run} timezone={timezone} linkRules={linkRules} />;
  return state.status === 'error' ? null : <p aria-hidden="true" style={{ minHeight: 'calc(var(--fs-label) * 1.34 + 8px)', margin: 0 }} />;
}
