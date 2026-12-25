import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useRouter } from '@tanstack/react-router';
import { api } from '../../api/client';
import { fieldsApi, fieldsKey } from '../../api/conversation-fields';
import type { FieldChange } from '../../api/conversation-fields';
import { useCreateMutation } from '../../api/use-create';
import { can } from '../../lib/can';
import { useBillingShown } from '../billing/billing-shown';
import { FieldsSection } from './fields/fields-section';
import { fieldsSettingsMessages as m } from './fields/messages';
import { everyPage, SettingsFrame } from './settings-frame';
import { settingsMessages } from './settings-messages';

// Settings → Conversation fields: the fields the team keeps on every conversation. Admins change them.
export function FieldsRoute() {
  const client = useQueryClient();
  const router = useRouter({ warn: false });
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const reads = can(me.data, 'conversations:read');
  const fields = useQuery({ queryKey: [...fieldsKey, 'counts'], queryFn: fieldsApi.listCounted, enabled: reads });
  const billingShown = useBillingShown(can(me.data, 'billing:read'));
  // The inbox reads the fields and their values again. A refused change reads the list again too.
  const refresh = () => Promise.all([client.invalidateQueries({ queryKey: fieldsKey }), client.invalidateQueries({ queryKey: ['conversation-field-values'] })]);
  // The same field sent again after a lost answer goes under the same key, so it is added once.
  const create = useCreateMutation({ create: fieldsApi.create, onSettled: refresh });
  // Mutations, so the app's own handling of a signed-out session or a locked workspace sees their refusals.
  const change = useMutation({ mutationFn: ({ id, value }: { id: string; value: FieldChange }) => fieldsApi.change(id, value), onSettled: refresh });
  const remove = useMutation({ mutationFn: (id: string) => fieldsApi.remove(id), onSettled: refresh });
  return <SettingsFrame page="/settings/fields" title={settingsMessages.conversationFields} lead={settingsMessages.fieldsLead} loading={me.isPending || (reads && fields.isPending)} shown={{ ...everyPage, billing: billingShown }}>
    {fields.isError && !fields.data
      ? <div role="alert" className="notice"><span>{m.loadFailed}</span> <button type="button" onClick={() => void fields.refetch()}>{m.tryAgain}</button></div>
      : fields.data && <FieldsSection fields={fields.data.items} limit={fields.data.limit} canEdit={can(me.data, 'workspace:update')}
        importLink={can(me.data, 'imports:run') ? <Link to="/settings/data" className="button">{m.importLink}</Link> : undefined}
        onCreate={(value) => create.mutateAsync(value)} onChange={(id, value) => change.mutateAsync({ id, value })} onDelete={(id) => remove.mutateAsync(id)}
        onReload={() => fields.refetch()}
        onShow={router ? (id) => void router.navigate({ to: '/', search: { status: 'all', field: `${id}.any` } }) : undefined} />}
  </SettingsFrame>;
}
