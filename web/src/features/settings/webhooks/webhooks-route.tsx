import { useCallback, useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate, useSearch } from '@tanstack/react-router';
import { api, InvalidRequestError } from '../../../api/client';
import { useCreateAction } from '../../../api/use-create';
import { deliveriesKey, webhooksApi, webhooksKey } from '../../../api/webhooks';
import type { NewWebhook, Resend, Webhook, WebhookChange, WebhookList } from '../../../api/webhooks';
import { can } from '../../../lib/can';
import { useBillingShown } from '../../billing/billing-shown';
import { everyPage, SettingsFrame } from '../settings-frame';
import { webhookMessages as m } from './messages';
import { SecretDialog } from './secret-dialog';
import { WebhookDeliveries, useHasFailed } from './webhook-deliveries';
import { WebhookDialog } from './webhook-dialog';
import { WebhookPage } from './webhook-page';
import type { Note } from './webhook-page';
import { testText } from './webhook-words';
import { WebhooksList } from './webhooks-list';
import '../fields/fields-settings.css';
import '../invites.css';
import './webhooks.css';

// WebhooksPage reads which webhook is open from the address and puts it there; the rest of the page takes both as props.
export function WebhooksPage() {
  const { webhook } = useSearch({ strict: false }) as { webhook?: unknown };
  const navigate = useNavigate();
  return <WebhooksRoute webhookId={typeof webhook === 'string' ? webhook : undefined}
    onOpen={(id, replace) => void navigate({ to: '/settings/webhooks', search: id ? { webhook: id } : {}, replace })} />;
}

export interface WebhooksRouteProps {
  // The webhook whose page is open (?webhook=); none shows the list.
  webhookId?: string;
  onOpen: (id?: string, replace?: boolean) => void;
}

// Settings → Webhooks (#336): the addresses the workspace tells about its conversations. An address often holds
// a key, so only those who change the workspace see them.
export function WebhooksRoute({ webhookId, onOpen }: WebhooksRouteProps) {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const changes = can(me.data, 'workspace:update');
  const sandbox = Boolean(me.data?.workspace.sandbox);
  const locked = !can(me.data, 'conversations:read') || !can(me.data, 'messages:read');
  const asks = changes && !sandbox;
  const list = useQuery({ queryKey: webhooksKey, queryFn: webhooksApi.list, enabled: asks });
  const billingShown = useBillingShown(can(me.data, 'billing:read'));
  return <SettingsFrame page="/settings/webhooks" title={m.title} lead={m.lead} loading={me.isPending || (asks && list.isPending)} shown={{ ...everyPage, billing: billingShown }}>
    {!changes || sandbox ? <section className="settings-card" aria-label={m.title}>
      {!changes ? <p className="muted-copy" data-quiet="state">{m.noPermission}</p> : <p className="notice" data-quiet="state"><span>{m.sandbox}</span></p>}
    </section>
      : list.isError && !list.data ? <section className="settings-card" aria-label={m.title}>
        <p role="alert" className="error-copy">{m.loadFailed} <button type="button" className="link-action" onClick={() => void list.refetch()}>{m.tryAgain}</button></p>
      </section>
        : list.data && <Webhooks data={list.data} timezone={me.data?.timezone ?? 'UTC'} locked={locked} webhookId={webhookId} onOpen={onOpen} />}
  </SettingsFrame>;
}

const reason = (error: unknown) => (error instanceof InvalidRequestError ? error.message : m.failed);
const codeOf = (error: unknown) => (error instanceof InvalidRequestError ? error.detail?.code : undefined);

type Box = { kind: 'add' } | { kind: 'edit' | 'secret'; id: string };

function Webhooks({ data, timezone, locked, webhookId, onOpen }: { data: WebhookList; timezone: string; locked: boolean; webhookId?: string; onOpen: WebhooksRouteProps['onOpen'] }) {
  const client = useQueryClient();
  const [box, setBox] = useState<Box>();
  // What the page of one webhook says or asks. A press on a row acts first and then opens the page, so this
  // lives over both; it is never in the address, so Back and reload send nothing again.
  const [note, setNote] = useState<{ id: string; note: Note }>();
  const [resentAll, setResentAll] = useState<{ id: string; text?: string; problem?: string }>();
  const [deleted, setDeleted] = useState<string>();
  const [focusRow, setFocusRow] = useState<string>();

  const refresh = useCallback(() => client.invalidateQueries({ queryKey: webhooksKey, exact: true }), [client]);
  const refreshLog = useCallback((id: string) => client.invalidateQueries({ queryKey: deliveriesKey(id) }), [client]);
  // Leaving a webhook's page forgets what it said.
  useEffect(() => () => {
    setNote((current) => (current?.id === webhookId ? undefined : current));
    setResentAll((current) => (current?.id === webhookId ? undefined : current));
  }, [webhookId]);

  const create = useCreateAction((value: NewWebhook, key) => webhooksApi.create(value, key));
  const test = useCreateAction((id: string, key) => webhooksApi.test(id, key));
  const rotate = useCreateAction((id: string, key) => webhooksApi.rotate(id, key));
  const resend = useCreateAction(({ id, body }: { id: string; body: Resend }, key) => webhooksApi.resend(id, body, key));
  // Mutations, so the app's own handling of a signed-out session or a locked workspace sees their refusals.
  const change = useMutation({ mutationFn: ({ id, value }: { id: string; value: WebhookChange }) => webhooksApi.change(id, value) });
  const remove = useMutation({ mutationFn: (id: string) => webhooksApi.remove(id) });

  const say = (id: string, next: Note) => setNote({ id, note: next });
  const save = async (hook: Webhook, value: Omit<WebhookChange, 'updated_at'>) => {
    try {
      return await change.mutateAsync({ id: hook.id, value: { updated_at: hook.updated_at, ...value } });
    } finally {
      await refresh();
    }
  };
  const sendTest = async (id: string) => {
    const { delivery } = await test.run(id);
    void refresh();
    void refreshLog(id);
    return delivery;
  };
  // Send test from a button: the page's line waits, then says the answer.
  const testFromPage = (hook: Webhook) => {
    setDeleted(undefined);
    say(hook.id, { kind: 'sending' });
    const answer = (next: Note) => setNote((current) => (current?.id === hook.id && current.note.kind === 'sending' ? { id: hook.id, note: next } : current));
    sendTest(hook.id).then((delivery) => answer({ kind: 'tested', answer: testText(delivery) }),
      (error: unknown) => answer({ kind: 'refused', text: codeOf(error) === 'rate_limited' ? m.testLimit : reason(error) }));
  };
  const setEnabled = async (hook: Webhook, enabled: boolean) => {
    setNote(undefined);
    setResentAll(undefined);
    try {
      await save(hook, { enabled });
      say(hook.id, { kind: enabled ? 'on' : 'off' });
    } catch (error) {
      say(hook.id, { kind: 'refused', text: reason(error) });
    }
    void refreshLog(hook.id);
  };
  const turnOff = (hook: Webhook) => {
    if (hook.waiting > 0) say(hook.id, { kind: 'ask-off' });
    else void setEnabled(hook, false);
  };
  const deleteHook = async (hook: Webhook) => {
    try {
      await remove.mutateAsync(hook.id);
    } catch (error) {
      say(hook.id, { kind: 'refused', text: reason(error) });
      return void refresh();
    }
    setNote(undefined);
    setDeleted(m.deleted(hook.name));
    onOpen(undefined, true);
    void refresh();
  };
  const resendAll = async (hook: Webhook) => {
    setResentAll(undefined);
    // The line that offered it goes: what happened is said over the log.
    setNote((current) => (current?.note.kind === 'on' ? undefined : current));
    try {
      const { queued } = await resend.run({ id: hook.id, body: { all_failed: true } });
      setResentAll({ id: hook.id, text: m.resentAll(queued) });
    } catch (error) {
      setResentAll({ id: hook.id, problem: codeOf(error) === 'webhook_off' ? m.offFirst : reason(error) });
    }
    void refresh();
    void refreshLog(hook.id);
  };
  const resendOne = async (hook: Webhook, body: Resend) => {
    const result = await resend.run({ id: hook.id, body });
    void refresh();
    void refreshLog(hook.id);
    return result;
  };
  // A row's action opens the page that shows what came of it.
  const open = (hook: Webhook) => {
    setDeleted(undefined);
    onOpen(hook.id);
  };

  const hook = data.items.find((each) => each.id === webhookId);
  const boxed = box && box.kind !== 'add' ? data.items.find((each) => each.id === box.id) : undefined;
  const clearFocus = useCallback(() => setFocusRow(undefined), []);

  return <>
    {hook
      ? <WebhookView key={hook.id} hook={hook} timezone={timezone} locked={locked} note={note?.id === hook.id ? note.note : undefined} busy={change.isPending || remove.isPending}
        resentAll={resentAll?.id === hook.id ? resentAll : undefined}
        onTest={() => testFromPage(hook)} onEdit={() => setBox({ kind: 'edit', id: hook.id })} onSecret={() => setBox({ kind: 'secret', id: hook.id })}
        onTurnOn={() => void setEnabled(hook, true)} onTurnOff={() => turnOff(hook)} onConfirmOff={() => void setEnabled(hook, false)}
        onAskDelete={() => say(hook.id, { kind: 'ask-delete' })} onDelete={() => void deleteHook(hook)} onCancel={() => setNote(undefined)}
        onResendAll={() => void resendAll(hook)} onResend={(body) => resendOne(hook, body)} />
      : <WebhooksList data={data} timezone={timezone} locked={locked} said={webhookId ? m.gone : deleted} focusRow={focusRow} onFocused={clearFocus}
        onAdd={() => { setDeleted(undefined); setBox({ kind: 'add' }); }} onOpen={open}
        onTest={(each) => { open(each); testFromPage(each); }} onEdit={(each) => setBox({ kind: 'edit', id: each.id })}
        onTurnOn={(each) => { open(each); void setEnabled(each, true); }} onTurnOff={(each) => { open(each); turnOff(each); }}
        onDelete={(each) => { open(each); say(each.id, { kind: 'ask-delete' }); }} />}
    {(box?.kind === 'add' || (box?.kind === 'edit' && boxed)) && <WebhookDialog key={box.kind === 'add' ? 'add' : boxed!.id} hook={boxed}
      onClose={() => setBox(undefined)}
      onMade={(id) => { setBox(undefined); setFocusRow(id); }}
      onCreate={async (value) => { const made = await create.run(value); void refresh(); return made; }}
      onChange={save} onTest={sendTest}
      onReload={async (id) => (await client.fetchQuery({ queryKey: webhooksKey, queryFn: webhooksApi.list, staleTime: 0 })).items.find((each) => each.id === id)} />}
    {box?.kind === 'secret' && boxed && <SecretDialog hook={boxed} timezone={timezone} onClose={() => setBox(undefined)}
      onRotate={async (id) => { const made = await rotate.run(id); void refresh(); return made; }} />}
  </>;
}

// The page of one webhook with its log.
function WebhookView({ hook, timezone, locked, note, busy, resentAll, onResendAll, onResend, ...actions }: {
  hook: Webhook; timezone: string; locked: boolean; note?: Note; busy: boolean; resentAll?: { text?: string; problem?: string };
  onTest: () => void; onEdit: () => void; onSecret: () => void; onTurnOn: () => void; onTurnOff: () => void; onConfirmOff: () => void;
  onAskDelete: () => void; onDelete: () => void; onCancel: () => void; onResendAll: () => void; onResend: (body: Resend) => Promise<{ queued: number }>;
}) {
  const hasFailed = useHasFailed(hook.id, !locked);
  const offered = note?.kind === 'on' && hasFailed && hook.enabled;
  return <WebhookPage {...actions} hook={hook} timezone={timezone} locked={locked} note={note} busy={busy} onResendAll={offered ? onResendAll : undefined}>
    {!locked && <WebhookDeliveries hook={hook} timezone={timezone} said={resentAll?.text} problem={resentAll?.problem} offered={offered} onResendAll={onResendAll} onResend={onResend} />}
  </WebhookPage>;
}
