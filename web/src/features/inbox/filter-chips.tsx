import { useContext, useEffect, useState } from 'react';
import { QueryClientContext } from '@tanstack/react-query';
import { resultsApi } from '../../api/results';
import type { Results } from '../../api/results';
import { assigneeNames } from '../../lib/assignee-names';
import { messages } from '../../messages';
import { XIcon } from '../../ui/icons';
import { zonedDay } from '../../lib/zoned-day';
import { formatMonthDay } from '../../lib/format-date';
import { listOf, withoutValue } from '../../lib/inbox-query-edit';
import type { InboxQueryKey } from '../../lib/inbox-query';
import { channelLabel, filterMessages as text } from './filter-messages';
import { fieldChips } from './fields/field-chips';
import { useFieldList } from './fields/field-filter';
import { filterWords, groupLabel, useGroupList } from './groups/group-filter';
import { changeOf, dateFilters, useChannelList } from './filter-part';
import type { FilterPartProps } from './filter-part';

// The chips of the active filters, one per value, each removing it, then Clear. They load with the Filter menu's chunk.

// The day before an exclusive end is the last day the person picked.
function lastDay(before: string, timeZone: string): string {
  return zonedDay(new Date(new Date(before).getTime() - 1).toISOString(), timeZone);
}

// Metrics counted on the conversations created a week earlier (docs/user/results.md).
const resolvedMetrics = new Set(['resolution', 'unresolved', 'without_resolve_time', 'reopened', 'handle']);

// A number of the results page: `<snapshot id>:<window>.<metric>`. With the page's numbers at hand (they
// are cached from Results, or read once) the chip says which side it counts and the days it covers.
// A number of one team member (`….satisfaction_bad.<agent id>`) carries their name, from the page's numbers or the team.
export function resultLabel(result: string, results: Results | undefined, timeZone: string, nameOf?: (agentId: string) => string): string {
  const [snapshot, key] = result.split(':');
  const [window, metric, agent] = (key ?? '').split('.');
  // A number of the imported history: one question's id follows the metric, it is not a teammate.
  if (window === 'history') return text.countedIn(text.historyMetrics[metric] ?? metric, text.yourHistory);
  const member = agent && (agent === 'unassigned' ? text.unassignedAgent
    : results?.current?.windows[window as '30d' | '7d']?.satisfaction?.by_agent.find((row) => row.agent?.id === agent)?.agent?.name ?? nameOf?.(agent) ?? text.unknownAgent);
  const metricName = `${text.resultMetrics[metric] ?? metric}${member ? ` · ${member}` : ''}`;
  const side = results?.current?.id === snapshot ? results.current : results?.baseline?.id === snapshot ? results.baseline : undefined;
  const numbers = side?.windows[window as '30d' | '7d'];
  if (!side || !numbers) return text.countedIn(metricName, text.resultWindows[window] ?? window);
  const name = side === results?.current ? 'Colliedesk' : side.source?.startsWith('helpscout:') ? 'Help Scout' : 'Freshdesk';
  const span = resolvedMetrics.has(metric) ? numbers.resolved_created : numbers.created;
  const day = (value: string) => zonedDayLabel(value, timeZone);
  return text.countedInSide(metricName, name, `${day(span.from)} – ${day(span.to)}`);
}

// A count of the team report: `<metric>:<from>:<to>` and maybe its row. The days are the workspace's calendar days, written as they are.
export function reportLabel(report: string, agentName: (id: string) => string, tagName: (id: string) => string): string {
  const [metric, from, to, kind, id] = report.split(':');
  const row = kind === 'agent' ? agentName(id) : kind === 'tag' ? `#${tagName(id)}` : kind === 'unassigned' ? text.unassignedAgent : kind === 'untagged' ? text.noTag : undefined;
  const day = (value: string, year: boolean) => new Intl.DateTimeFormat('en', { month: 'short', day: 'numeric', timeZone: 'UTC', ...(year ? { year: 'numeric' } : {}) })
    .format(new Date(`${value}T00:00:00Z`));
  const range = from === to ? day(to, true) : `${day(from, from.slice(0, 4) !== to.slice(0, 4))} – ${day(to, true)}`;
  return text.countedIn(`${text.reportMetrics[metric] ?? metric}${row ? ` · ${row}` : ''}`, range);
}

function zonedDayLabel(value: string, timeZone: string): string {
  try {
    return new Intl.DateTimeFormat('en', { month: 'short', day: 'numeric', year: 'numeric', timeZone }).format(new Date(value));
  } catch {
    return new Intl.DateTimeFormat('en', { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' }).format(new Date(value));
  }
}

interface Chip {
  key: InboxQueryKey;
  value?: string;
  // field names the filter ("Priority"); a chip that is a whole sentence ("Waiting on us") has none.
  field?: string;
  text: string;
  // The conditions a chip of a team's field takes off.
  raws?: string[];
}

// Back to the view a number was opened on. "In your history" also shows 30-day numbers, so their id alone does not say.
function backToNumber(result: string): string {
  let fromHistory = result.includes(':history.');
  try { fromHistory ||= sessionStorage.getItem('colliedesk.results-view') === 'history'; } catch { /* no storage */ }
  return fromHistory ? '/results?view=history' : result.includes(':7d.') ? '/results?window=7d' : '/results?view=numbers';
}

export function FilterChips(props: FilterPartProps) {
  const { query, tags, agents, timezone, conversations, scopeChannel } = props;
  const { change: onChange } = changeOf(props);
  // The numbers of the results page name the side and days of a result chip: cached from Results, or
  // read once for a link opened directly.
  const cached = useContext(QueryClientContext)?.getQueryData<Results>(['results']);
  const [fetched, setFetched] = useState<Results>();
  useEffect(() => {
    if (!query.result || cached) return undefined;
    let live = true;
    resultsApi.get().then((value) => { if (live) setFetched(value); }, () => {});
    return () => { live = false; };
  }, [query.result, cached]);
  const results = cached ?? fetched;
  // The channel the list's title names has no chip: the title already says it.
  const chipChannels = listOf(query, 'channel_id').filter((id) => id !== scopeChannel);
  const channelList = useChannelList(chipChannels.length > 0);
  const channelName = (id: string) => {
    const channel = channelList?.items.find((item) => item.id === id);
    return !channel ? messages.unknownChannel : channel.deleted_at ? text.removedChannel(channel.name) : channel.name;
  };
  const teammates = assigneeNames(agents);
  const agentName = (id: string) => teammates.get(id) ?? text.unknownAgent;
  const assigneeLabel = (value: string) => (value === 'me' ? messages.assignToMe : value === 'unassigned' ? messages.unassigned : value === 'anyone' ? text.anyoneAssigned : agentName(value));
  const tagName = (id: string) => tags.find((tag) => tag.id === id)?.name ?? text.unknownTag;
  const fieldList = useFieldList(Boolean(query.field));
  const groupList = useGroupList(Boolean(query.group));
  // In the order of the Filter menu.
  const chips: Chip[] = [
    ...listOf(query, 'priority').map((value) => ({ key: 'priority' as const, value, field: text.priority, text: messages.priorities[value as keyof typeof messages.priorities] ?? value })),
    ...listOf(query, 'assignee').map((value) => ({ key: 'assignee' as const, value, field: text.assignee, text: assigneeLabel(value) })),
    ...listOf(query, 'group').map((value) => ({ key: 'group' as const, value, field: filterWords.group, text: groupLabel(value, groupList) })),
    ...listOf(query, 'tag').map((value) => ({ key: 'tag' as const, value, field: text.tag, text: tagName(value) })),
    ...fieldChips(listOf(query, 'field'), fieldList).map((chip) => ({ key: 'field' as const, value: chip.raws[0], field: chip.name, text: chip.text, raws: chip.raws })),
    ...(query.contact ? [{ key: 'contact' as const, field: text.contact, text: conversations?.find((item) => item.contact_id === query.contact)?.contact_name ?? text.selectedContact }] : []),
    ...(query.awaiting === 'team' || query.awaiting === 'customer' ? [{ key: 'awaiting' as const, text: text.awaitingOptions[query.awaiting] }] : []),
    ...(query.has_pending_draft !== undefined ? [{ key: 'has_pending_draft' as const, text: query.has_pending_draft ? text.hasPendingDraft : text.noPendingDraft }] : []),
    ...(query.delivery_failed !== undefined ? [{ key: 'delivery_failed' as const, text: query.delivery_failed ? text.deliveryFailed : text.noDeliveryFailed }] : []),
    ...(query.ai_to_check ? [{ key: 'ai_to_check' as const, text: text.aiToCheck }] : []),
    ...listOf(query, 'sla').map((value) => ({ key: 'sla' as const, value, field: text.targets, text: text.targetStates[value as 'overdue' | 'due_soon'] ?? value })),
    ...listOf(query, 'channel').map((value) => ({ key: 'channel' as const, value, field: text.channel, text: channelLabel(value) })),
    ...chipChannels.map((value) => ({ key: 'channel_id' as const, value, field: text.channel, text: channelName(value) })),
    ...(query.source === 'imported' || query.source === 'native' ? [{ key: 'source' as const, field: text.source, text: text.sources[query.source] }] : []),
    ...(query.organization ? [{ key: 'organization' as const, field: text.organization, text: query.organization }] : []),
    ...(query.ref ? [{ key: 'ref' as const, field: text.reference, text: query.ref }] : []),
    ...(query.result ? [{ key: 'result' as const, text: resultLabel(query.result, results, timezone, agentName) }] : []),
    ...(query.report ? [{ key: 'report' as const, text: reportLabel(query.report, agentName, tagName) }] : []),
    ...listOf(query, 'satisfaction').map((value) => ({ key: 'satisfaction' as const, value, field: text.rating, text: text.ratings[value] ?? value })),
    ...(query.rated_after ? [{ key: 'rated_after' as const, field: text.rated, text: text.ratedAfter(formatMonthDay(query.rated_after, timezone)) }] : []),
    ...(query.rated_before ? [{ key: 'rated_before' as const, field: text.rated, text: text.ratedBefore(formatMonthDay(query.rated_before, timezone)) }] : []),
    ...dateFilters.flatMap(([name, after, before]) => (query[after] || query[before]
      ? [{ key: after, field: text[name], text: text.dateRange(query[after] ? zonedDay(query[after], timezone) : undefined, query[before] ? lastDay(query[before], timezone) : undefined) }]
      : [])),
  ];
  if (chips.length === 0) return null;
  const removeChip = (chip: Chip) => {
    let next = withoutValue(query, chip.key, chip.value);
    for (const raw of chip.raws ?? []) next = withoutValue(next, chip.key, raw);
    // A date chip stands for both ends of its range.
    for (const [, after, before] of dateFilters) if (chip.key === after) next = withoutValue(next, before);
    onChange?.(next);
  };
  return (
    <div className="filter-chips">
      <ul aria-label={text.active}>
        {chips.map((chip) => {
          const label = chip.field ? `${chip.field}: ${chip.text}` : chip.text;
          // The field reads quieter than its value; a screen reader hears "Priority: Urgent".
          // A long field name gives way in its chip; the title keeps both in full.
          return <li key={`${chip.key}:${chip.value ?? ''}`} title={chip.raws ? label : undefined}>
            {chip.field && <span className="chip-field">{chip.field}<span className="sr-only">: </span></span>}<span className="chip-value">{chip.text}</span>
            <button type="button" className="chip-remove" aria-label={text.remove(label)} onClick={() => removeChip(chip)}><XIcon /></button></li>;
        })}
      </ul>
      {/* Clear goes back to Open in the same place: the channel the title names is where the list is, not a filter. */}
      <button type="button" className="link-button chips-clear" onClick={() => onChange?.(scopeChannel ? { channel_id: scopeChannel } : {})}>{text.clearAll}</button>
      {query.result && <a href={backToNumber(query.result)} className="link-button">{text.backToResults}</a>}
      {/* Back to the same days of the Team report: the page names them by their preset again. */}
      {query.report && <a href={`/results?from=${query.report.split(':')[1]}&to=${query.report.split(':')[2]}`} className="link-button">{text.backToResults}</a>}
      {(query.result || query.report) && <p className="filter-chips-note">{text.anyStatus}</p>}
    </div>
  );
}
