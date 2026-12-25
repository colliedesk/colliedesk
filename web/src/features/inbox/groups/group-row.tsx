import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { api } from '../../../api/client';
import type { UpdateConversationRequest } from '../../../api/client';
import { groupsQuery, inUse } from '../../../api/groups';
import type { Conversation, TeamMember } from '../../../api/schemas';
import { useHolds } from '../../../lib/permissions-context';
import { messages } from '../../../messages';
import { UsersIcon } from '../../../ui/icons';
import { ActionMenu } from '../action-menu';
import { groupMessages as m } from './group-messages';
import { GroupChoices, PeopleChoices } from './group-menu';
import type { Person } from './group-menu';

// The sidebar's groups come in the same chunk (app.tsx): a chunk of their own would be listed in the first bundle.
export { SidebarGroups } from '../../shell/sidebar-groups';

export interface GroupFieldsProps {
  conversation: Conversation;
  onUpdate?: (conversationId: string, value: UpdateConversationRequest) => void | Promise<unknown>;
  // The Assignee row as it is without a group.
  assigneeRow: ReactNode;
}

// GroupFields draws the Group row of the details and, for a conversation in a group, the Assignee menu that offers
// the group's people first (#442). The state belongs to one conversation: another starts afresh.
export function GroupFields(props: GroupFieldsProps) {
  return <Rows key={props.conversation.id} {...props} />;
}

type Field = 'group' | 'assignee';
// What a move did, and what the conversation holds while the line is true of it.
interface Said { text: string; group: string; assignee: string; undo?: { group: string | null; assignee: string } }

const fieldName: Record<Field, string> = { group: m.group, assignee: messages.assignee };
const personOf = (agent: TeamMember): Person => ({ id: agent.id, name: agent.display_name || agent.email, deactivated: Boolean(agent.deactivated_at) });

function Rows({ conversation, onUpdate, assigneeRow }: GroupFieldsProps) {
  const id = useId();
  const holds = useHolds();
  const client = useQueryClient();
  const readsTeam = holds('team:read');
  const groups = useQuery(groupsQuery).data?.items;
  const team = useQuery({ queryKey: ['agents'], queryFn: api.agents, enabled: readsTeam }).data?.items;
  const agents = team ?? [];
  const myId = useQuery({ queryKey: ['me'], queryFn: api.me, enabled: false }).data?.agent?.id;
  // The pick on its way shows at once; one the server refuses goes back, with a line that says so.
  const [pending, setPending] = useState<{ group?: string | null; assignee?: string | null }>({});
  const [failed, setFailed] = useState<Field>();
  const [said, setSaid] = useState<Said>();
  const [refused, setRefused] = useState<string>();
  // The menus go back to their short lists each time they close.
  const [closed, setClosed] = useState(0);
  const groupRow = useRef<HTMLDivElement>(null);
  // The latest pick of each field: an earlier one's answer, or refusal, no longer speaks for it.
  const latest = useRef<Partial<Record<Field, object>>>({});
  const undoing = useRef(false);

  const used = inUse(groups);
  const current = conversation.group ?? null;
  if (!current && used.length === 0) return <>{assigneeRow}</>;
  const groupId = pending.group === undefined ? current?.id ?? null : pending.group;
  const assignee = pending.assignee === undefined ? conversation.assignee_id : pending.assignee;
  const shownGroup = groupId === null ? undefined : groups?.find((group) => group.id === groupId);
  const groupName = groupId === null ? m.noGroup : shownGroup?.name ?? current?.name ?? '';
  const archived = shownGroup ? Boolean(shownGroup.archived_at) : current?.archived;
  const groupText = groupId !== null && archived ? m.archived(groupName) : groupName;
  const nameOf = (agentId: string) => (agentId === myId ? messages.assignToMe : agents.find((agent) => agent.id === agentId)?.display_name
    || agents.find((agent) => agent.id === agentId)?.email || messages.anotherTeammate);
  const who = (agentId: string) => (agentId === myId ? m.you : nameOf(agentId));
  const canChange = holds('conversations:update') && Boolean(onUpdate);
  // The group's people are read only with team:read; without it the Assignee row stays as it is.
  const within = canChange && team && shownGroup?.members ? shownGroup : undefined;
  const holderPeople = agents.filter((agent) => !agent.deactivated_at || agent.id === conversation.assignee_id).map(personOf);

  const save = async (field: Field, value: string | null, changes: UpdateConversationRequest): Promise<Conversation | undefined> => {
    setFailed(undefined);
    setSaid(undefined);
    setRefused(undefined);
    setPending((now) => ({ ...now, [field]: value }));
    const token = {};
    latest.current[field] = token;
    try {
      const changed = await onUpdate!(conversation.id, changes) as Conversation | undefined;
      return latest.current[field] === token ? changed : undefined;
    } catch {
      if (latest.current[field] === token) setFailed(field);
    } finally {
      if (latest.current[field] === token) {
        delete latest.current[field];
        setPending((now) => ({ ...now, [field]: undefined }));
      }
    }
  };

  const move = async (to: string | null) => {
    // Against what shows: the group picked back before the first move is saved is a move too.
    if (to === groupId) return;
    // With a move still on its way, who held it before this one is not known, so nothing is said about them.
    const alone = !latest.current.group;
    const before = { group: current?.id ?? null, assignee: conversation.assignee_id };
    const changed = await save('group', to, { group_id: to });
    if (alone && changed && before.assignee && changed.assignee_id === null && changed.group) {
      setSaid({ text: before.assignee === myId ? m.movedYours(changed.group.name) : m.moved(changed.group.name, nameOf(before.assignee)),
        group: changed.group.id, assignee: '', undo: { group: before.group, assignee: before.assignee } });
    }
  };

  // Undo never takes the conversation from someone who took it, nor moves one that moved again.
  const undo = async (line: Said & { undo: NonNullable<Said['undo']> }) => {
    // A second press while the first runs would read its own result as someone else's move.
    if (undoing.current) return;
    undoing.current = true;
    try {
      await takeBack(line);
    } finally {
      undoing.current = false;
    }
  };
  const takeBack = async (line: Said & { undo: NonNullable<Said['undo']> }) => {
    const back = line.undo;
    let fresh: Conversation;
    try {
      fresh = await api.conversation(conversation.id);
    } catch {
      setFailed('group');
      return;
    }
    if ((fresh.group?.id ?? '') !== line.group || fresh.assignee_id) {
      setSaid(undefined);
      setRefused((fresh.group?.id ?? '') !== line.group ? m.movedSince : m.takenSince(who(fresh.assignee_id!)));
      void client.invalidateQueries({ queryKey: ['conversations'] });
      return;
    }
    const changed = await save('group', back.group, { group_id: back.group, assignee_id: back.assignee });
    if (!changed) return;
    const name = back.group ? groups?.find((group) => group.id === back.group)?.name ?? changed.group?.name ?? '' : '';
    setSaid({ text: back.group ? m.backIn(name, who(back.assignee)) : m.outAgain(who(back.assignee)), group: back.group ?? '', assignee: back.assignee });
    groupRow.current?.querySelector('summary')?.focus();
  };

  // The line is true of the conversation it was said about only.
  const line = said && (current?.id ?? '') === said.group && (conversation.assignee_id ?? '') === said.assignee ? said : undefined;
  const assigneeName = assignee ? nameOf(assignee) : messages.unassigned;
  const toggle = (field: Field) => (open: boolean) => {
    if (!open) setClosed((count) => count + 1);
    else if (field === 'group') groupRow.current?.querySelector('input')?.focus();
  };

  return <>
    <div className="property-row" ref={groupRow}><span id={`${id}-group`}>{m.group}</span>
      {canChange ? <ActionMenu<string | null> className="property-menu grp-pick" label={m.group} labelledBy={`${id}-group ${id}-group-value`} disabled={false}
        summary={<><span className="grp-mark" aria-hidden="true"><UsersIcon /></span><span id={`${id}-group-value`} data-none={groupId === null || undefined}>{groupText}</span></>}
        onToggle={toggle('group')} onApply={(to) => void move(to)}>
        {(apply) => <GroupChoices key={closed} groups={used} held={(each) => each === groupId} onPick={apply} />}
      </ActionMenu> : <span className="grp-fixed">{groupText}</span>}
    </div>
    <span aria-live="polite" className={line ? 'grp-said' : 'sr-only'}>{line && <><span>{line.text}</span>
      {line.undo && <button type="button" className="link-button" onClick={() => void undo(line as Said & { undo: NonNullable<Said['undo']> })}>{m.undo}</button>}</>}</span>
    {refused && <p className="grp-said error-copy" role="alert">{refused}</p>}
    {failed === 'group' && <p role="alert" className="error-copy property-error">{messages.notSaved(fieldName.group)}</p>}
    {within ? <><div className="property-row"><span id={`${id}-assignee`}>{messages.assignee}</span>
      <ActionMenu<string | null> className="property-menu grp-pick" label={messages.assignee} labelledBy={`${id}-assignee ${id}-assignee-value`} disabled={false}
        summary={<><span className="grp-mark" aria-hidden="true"><span className="grp-ring" data-none={!assignee || undefined} /></span><span id={`${id}-assignee-value`}>{assigneeName}</span></>}
        onToggle={toggle('assignee')} onApply={(to) => void save('assignee', to, { assignee_id: to })}>
        {(apply) => <PeopleChoices key={closed} group={within} people={holderPeople} holder={assignee} currentAgentId={myId} onPick={apply} />}
      </ActionMenu></div>
      {failed === 'assignee' && <p role="alert" className="error-copy property-error">{messages.notSaved(fieldName.assignee)}</p>}</> : assigneeRow}
  </>;
}

