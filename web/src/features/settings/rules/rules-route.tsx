import { useMemo } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../../api/client';
import { arrivalRulesApi } from '../../../api/arrival-rules';
import { groupsQuery } from '../../../api/groups';
import type { ArrivalRule } from '../../../api/arrival-rules';
import { useCreateMutation } from '../../../api/use-create';
import { can } from '../../../lib/can';
import { useBillingShown } from '../../billing/billing-shown';
import { everyPage, SettingsFrame } from '../settings-frame';
import { ruleMessages as m } from './rule-messages';
import { draftOf, inputOf } from './rule-sheet';
import type { RuleDraft } from './rule-sheet';
import { RulesSection } from './rules-section';

type Change = Partial<RuleDraft> & { enabled?: boolean; position?: number };

// The request body of a change: what the form or the row changed, with the version of the rule it was made on. The
// kind of a rule never changes, so it is never sent; a rule after a wait sends its whole wait with the form.
function changeOf(rule: ArrivalRule, change: Change) {
  const { enabled, position, ...draft } = change;
  const form = Object.keys(draft).length > 0 ? inputOf({ ...draftOf(rule), ...draft, trigger: rule.trigger }) : undefined;
  return { updated_at: rule.updated_at, ...(enabled === undefined ? {} : { enabled }), ...(position === undefined ? {} : { position }),
    ...(form ? { name: form.name, match: form.match, conditions: form.conditions, actions: form.actions, ...(form.wait ? { wait: form.wait } : {}) } : {}) };
}

// Settings → Rules: the rules of the workspace, on arrival and after a wait. Whoever reads channels reads them; changing them takes the
// right to update channels (Admin).
export function RulesRoute({ focus }: { focus?: string }) {
  const client = useQueryClient();
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const reads = can(me.data, 'channels:read');
  const canEdit = can(me.data, 'channels:update');
  const rules = useQuery({ queryKey: ['rules'], queryFn: arrivalRulesApi.list, enabled: reads });
  // The editor offers the team and the tags; only someone who may change rules opens it.
  const team = useQuery({ queryKey: ['agents'], queryFn: api.agents, enabled: canEdit && can(me.data, 'team:read') });
  const tags = useQuery({ queryKey: ['tags'], queryFn: api.tags, enabled: canEdit && can(me.data, 'tags:read') });
  const groups = useQuery({ ...groupsQuery, enabled: canEdit && can(me.data, 'conversations:read') });
  const billingShown = useBillingShown(can(me.data, 'billing:read'));
  const reload = async () => (await client.fetchQuery({ queryKey: ['rules'], queryFn: arrivalRulesApi.list, staleTime: 0 })).items;
  const settled = () => client.invalidateQueries({ queryKey: ['rules'] });
  // Mutations, so the app's own handling of a signed-out session or a locked workspace sees their refusals. Every
  // change reads the list again: a move or a delete changes the places of the others.
  const create = useCreateMutation({ create: (draft: RuleDraft, key: string) => arrivalRulesApi.create(inputOf(draft), key), onSettled: settled });
  const update = useMutation({ mutationFn: ({ rule, change }: { rule: ArrivalRule; change: Change }) => arrivalRulesApi.update(rule.id, changeOf(rule, change)), onSettled: settled });
  const remove = useMutation({ mutationFn: (rule: ArrivalRule) => arrivalRulesApi.remove(rule.id), onSettled: settled });
  const restore = useMutation({ mutationFn: (id: string) => arrivalRulesApi.restore(id), onSettled: settled });
  const agents = useMemo(() => (team.data?.items ?? []).filter((person) => !person.deactivated_at).map((person) => ({ id: person.id, name: person.display_name || person.email })), [team.data]);
  const tagChoices = useMemo(() => (tags.data?.items ?? []).map((tag) => ({ id: tag.id, name: tag.name })), [tags.data]);
  return <SettingsFrame page="/settings/rules" title={m.title} lead={m.lead} loading={me.isPending} shown={{ ...everyPage, billing: billingShown }}>
    {!reads ? null
      : rules.isError && !rules.data ? <div role="alert" className="notice"><span>{m.loadFailed}</span> <button type="button" onClick={() => void rules.refetch()}>{m.tryAgain}</button></div>
      : rules.isPending ? <div className="settings-card rules-loading" aria-busy="true"><span className="sr-only">{m.title}</span><span /><span /><span /></div>
      : <RulesSection rules={rules.data.items} canEdit={canEdit} agents={agents} teamGroups={groups.data?.items} tags={tagChoices} timezone={me.data?.timezone ?? 'UTC'} focus={focus}
        onCreate={(draft) => create.mutateAsync(draft)}
        onUpdate={(rule, change) => update.mutateAsync({ rule, change })}
        onDelete={(rule) => remove.mutateAsync(rule)}
        onRestore={(id) => restore.mutateAsync(id)}
        loadTrash={async () => (await arrivalRulesApi.trash()).items}
        onReload={reload} />}
  </SettingsFrame>;
}
