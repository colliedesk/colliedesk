import { QueryClientContext, useQuery } from '@tanstack/react-query';
import { useContext, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { BulkConversationChanges } from '../../../api/client';
import { groupsQuery, inUse } from '../../../api/groups';
import type { Conversation, TeamMember } from '../../../api/schemas';
import { assigneeNames } from '../../../lib/assignee-names';
import { useHolds } from '../../../lib/permissions-context';
import { UserIcon, UsersIcon } from '../../../ui/icons';
import { ActionMenu } from '../action-menu';
import { bulkActionMessages } from '../bulk-action-messages';
import { groupMessages as m } from './group-messages';
import { GroupChoices, PeopleChoices } from './group-menu';
import type { Held } from './group-menu';

interface BulkAssignProps {
  selected: Conversation[];
  agents: TeamMember[];
  currentAgentId?: string;
  busy: boolean;
  onApply: (changes: BulkConversationChanges, said?: (result: unknown) => string) => void;
  // The Assign to menu as it is where the selection is not of one group.
  children: ReactNode;
}

// BulkAssign draws Assign to, offering the group's people first where the whole selection is of one group, and after
// it Put in group, where the workspace has groups (#442).
export function BulkAssign(props: BulkAssignProps) {
  // A bar drawn alone, with no query client, has nothing to read groups with.
  const client = useContext(QueryClientContext);
  return client ? <Menus {...props} /> : <>{props.children}</>;
}

function Menus({ selected, agents, currentAgentId, busy, onApply, children }: BulkAssignProps) {
  const holds = useHolds();
  const names = assigneeNames(agents);
  const used = inUse(useQuery(groupsQuery).data?.items);
  const box = useRef<HTMLDivElement>(null);
  // The menus go back to their short lists each time they close.
  const [closed, setClosed] = useState(0);
  // Closed, a menu goes back to its short list; opened, the group search (past ten) takes the focus.
  const reset = (open: boolean) => { if (!open) setClosed((count) => count + 1); };
  const toGroups = (open: boolean) => { if (open) box.current?.querySelector('input')?.focus(); else reset(false); };
  const first = selected[0]?.group?.id;
  const one = first !== undefined && selected.every((item) => item.group?.id === first) ? used.find((group) => group.id === first) : undefined;
  // The group's people are read only with team:read.
  const within = holds('team:read') && one?.members ? one : undefined;
  const held = (id: string | null): Held => {
    const there = selected.filter((item) => (item.group?.id ?? null) === id).length;
    return there === 0 ? false : there === selected.length || 'mixed';
  };
  return <>
    {within ? <ActionMenu<string | null> className="grp-pick" label={bulkActionMessages.assignTo} icon={<UserIcon />} disabled={busy} onToggle={reset}
      onApply={(assignee) => onApply({ assignee_id: assignee })}>
      {(apply) => <PeopleChoices key={closed} group={within} currentAgentId={currentAgentId} onPick={apply}
        people={agents.filter((agent) => !agent.deactivated_at).map((agent) => ({ id: agent.id, name: names.get(agent.id)!, fullName: agent.display_name }))} />}
    </ActionMenu> : children}
    {used.length > 0 && <ActionMenu<string | null> className="grp-pick" label={m.putInGroup} icon={<UsersIcon />} disabled={busy} onToggle={toGroups}
      onApply={(id) => {
        const name = used.find((group) => group.id === id)?.name;
        onApply({ group_id: id }, name === undefined ? undefined : (result) => {
          const count = (result as { unassigned?: number } | undefined)?.unassigned;
          return count ? m.unassigned(count, name) : '';
        });
      }}>
      {(apply) => <GroupChoices key={closed} box={box} groups={used} held={held} onPick={apply} />}
    </ActionMenu>}
  </>;
}
