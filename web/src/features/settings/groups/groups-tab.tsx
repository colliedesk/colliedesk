import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useRouter } from '@tanstack/react-router';
import { api } from '../../../api/client';
import { groupsApi, groupsKey } from '../../../api/groups';
import type { GroupChange } from '../../../api/groups';
import { useCreateMutation } from '../../../api/use-create';
import { can } from '../../../lib/can';
import { messages } from '../../../messages';
import { useBillingShown } from '../../billing/billing-shown';
import { useInvites } from '../use-invites';
import { GroupsSection } from './groups-section';
import { groupsMessages as m } from './messages';
import { mayAsk } from './waiting-invite';

// Settings → Members → Groups. Whoever reads conversations reads them; changing them takes workspace:update.
export function GroupsTab({ onShow }: { onShow?: (id: string) => void }) {
  const client = useQueryClient();
  const router = useRouter({ warn: false });
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const reads = can(me.data, 'conversations:read');
  const canEdit = can(me.data, 'workspace:update');
  const readsTeam = can(me.data, 'team:read');
  const groups = useQuery({ queryKey: [...groupsKey, 'counts'], queryFn: groupsApi.listCounted, enabled: reads });
  const team = useQuery({ queryKey: ['agents'], queryFn: api.agents, enabled: canEdit && readsTeam });
  // The invite list says whether this server sends mail and how many seats are left: read once someone waits.
  const canInvite = canEdit && can(me.data, 'team:invite');
  const invites = useInvites(canInvite && Boolean(groups.data?.items.some((group) => !group.archived_at && group.waiting?.some(mayAsk))));
  const role = invites.roles.data?.items.find((each) => each.system === 'agent');
  const billingLink = useBillingShown(can(me.data, 'billing:read'));
  // The sidebar, the inbox and the rules name groups too; a refused change reads the list again as well.
  const refresh = () => Promise.all([groupsKey, ['conversations'], ['conversation'], ['rules']].map((queryKey) => client.invalidateQueries({ queryKey })));
  // The same group sent again after a lost answer goes under the same key, so it is made once.
  const create = useCreateMutation({ create: groupsApi.create, onSettled: refresh });
  // Mutations, so the app's own handling of a signed-out session or a locked workspace sees their refusals.
  const change = useMutation({ mutationFn: ({ id, value }: { id: string; value: GroupChange }) => groupsApi.change(id, value), onSettled: refresh });
  const remove = useMutation({ mutationFn: (id: string) => groupsApi.remove(id), onSettled: refresh });
  const link = (to: '/settings/data' | '/settings/rules', text: string, className?: string) =>
    router ? <Link to={to} className={className}>{text}</Link> : <a href={to} className={className}>{text}</a>;

  if (groups.isError && !groups.data) return <div role="alert" className="notice"><span>{m.loadFailed}</span> <button type="button" onClick={() => void groups.refetch()}>{m.tryAgain}</button></div>;
  if (me.isPending || (reads && groups.isPending)) return <p role="status" className="empty-copy">{messages.loading}</p>;
  if (!reads) return <p className="empty-copy">{m.cannotRead}</p>;
  if (!groups.data) return null;
  return <GroupsSection groups={groups.data.items} limit={groups.data.limit} canEdit={canEdit}
    inviting={canInvite && role && invites.section.loaded ? { role, canEmail: invites.section.canEmail, noSeats: invites.section.seatsLeft === 0, canRevoke: can(me.data, 'team:revoke'), billingLink } : undefined}
    team={readsTeam ? team.data?.items.map((agent) => ({ id: agent.id, name: agent.display_name || agent.email, email: agent.email, deactivated: Boolean(agent.deactivated_at) })) ?? [] : undefined}
    importLink={can(me.data, 'imports:run') ? link('/settings/data', m.importLink, 'button') : undefined}
    importPage={canInvite && can(me.data, 'imports:run') ? link('/settings/data', m.importPage) : undefined}
    ruleLink={can(me.data, 'channels:update') ? link('/settings/rules', m.addRule) : undefined}
    onCreate={(value) => create.mutateAsync(value)} onChange={(id, value) => change.mutateAsync({ id, value })} onDelete={(id) => remove.mutateAsync(id)}
    onReload={() => groups.refetch().then((read) => read.data?.items)}
    onShow={onShow ?? (router ? (id) => void router.navigate({ to: '/', search: { status: 'all', group: id } }) : undefined)} />;
}
