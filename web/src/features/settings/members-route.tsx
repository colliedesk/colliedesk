import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, InvalidRequestError, PlanLimitError } from '../../api/client';
import { groupsQuery, inUse } from '../../api/groups';
import { can } from '../../lib/can';
import { useScrollToHashWhenReady } from '../../lib/scroll-to-hash';
import { messages } from '../../messages';
import { useBillingShown } from '../billing/billing-shown';
import { RolesSection } from './roles/role-list';
import type { TabChange } from '../../ui/tabs';
import type { MembersTab } from './settings-anchors';
import { SettingsPage } from './settings-page';
import { TeamSection } from './team-section';
import { useInvites } from './use-invites';
import { pendingInvite } from './invite-list';

// Settings → Members: everyone who can sign in, the invites that add people and, under Advanced, the roles they
// hold, one tab each. A person whose roles may not read the team (team:read) is asked for none of it.
export function MembersRoute({ tab, onTab }: { tab?: MembersTab; onTab?: (tab: MembersTab, how: TabChange) => void } = {}) {
  const client = useQueryClient();
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const readsTeam = can(me.data, 'team:read');
  const invites = useInvites(readsTeam);
  const team = useQuery({ queryKey: ['agents'], queryFn: api.agents, enabled: readsTeam });
  const groups = useQuery({ ...groupsQuery, enabled: can(me.data, 'conversations:read') });
  const refresh = (key: string) => client.invalidateQueries({ queryKey: [key] });
  // A team change also moves seats, sessions and assignments, so every view that shows them reloads.
  const afterTeamChange = () => { for (const key of ['agents', 'sessions', 'invites', 'billing', 'conversations', 'me', 'roles']) void refresh(key); };
  const updateAgent = useMutation({
    mutationFn: ({ id, ...change }: { id: string; first_name?: string; last_name?: string; display_name?: string; public_name?: string | null; active?: boolean; reassign_to?: string | null }) => api.updateAgent(id, change),
    // A rename also shows in the account menu when it is your own row.
    onSuccess: afterTeamChange,
  });
  const setRoles = useMutation({ mutationFn: ({ id, roleIds }: { id: string; roleIds: string[] }) => api.setAgentRoles(id, roleIds), onSuccess: afterTeamChange });
  const billingShown = useBillingShown(can(me.data, 'billing:read'));
  const loading = me.isPending || (readsTeam && invites.invites.isPending);
  useScrollToHashWhenReady(!loading);
  const roles = invites.roles;
  const activePeople = team.data?.items.filter((member) => !member.deactivated_at).length;
  const pendingInvites = invites.section.invites.filter(pendingInvite).length;
  return <SettingsPage page="members" sandbox={me.data?.workspace?.sandbox} membersTab={tab} onMembersTab={onTab} memberCounts={{ people: activePeople, invites: readsTeam ? pendingInvites : undefined, groups: inUse(groups.data?.items).length || undefined }} loading={loading} timezone={me.data?.timezone ?? 'UTC'} showBilling={billingShown} showInvites={readsTeam}
    invitesSection={invites.section} canCreateInvites={can(me.data, 'team:invite')} canRevokeInvites={can(me.data, 'team:revoke')} canManageRoles={can(me.data, 'team:manage_roles')}
    billingLink={billingShown} inviteRoles={roles.data?.items} myPermissions={me.data?.permissions}
    error={invites.revokeError}
    teamSection={readsTeam ? <TeamSection members={team.data?.items ?? []} currentAgentId={me.data?.agent.id} canManage={can(me.data, 'team:manage_roles')}
      roles={roles.data?.items} myPermissions={me.data?.permissions} timezone={me.data?.timezone ?? 'UTC'}
      error={updateAgent.error instanceof PlanLimitError || updateAgent.error instanceof InvalidRequestError ? updateAgent.error.message : updateAgent.isError ? messages.settingsActionFailed : undefined}
      onSetRoles={(id, roleIds) => setRoles.mutateAsync({ id, roleIds })}
      memberNow={(id) => client.getQueryData<typeof team.data>(['agents'])?.items.find((member) => member.id === id)}
      onRename={(id, names) => updateAgent.mutateAsync({ id, ...names })}
      onDeactivate={(id, reassignTo) => updateAgent.mutate({ id, active: false, ...(reassignTo ? { reassign_to: reassignTo } : {}) })}
      onReactivate={(id) => updateAgent.mutate({ id, active: true })} /> : undefined}
    rolesSection={readsTeam ? <RolesSection /> : undefined} />;
}
