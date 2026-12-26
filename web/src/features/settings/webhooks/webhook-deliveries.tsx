import { useEffect, useId, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { Ref } from 'react';
import { InvalidRequestError } from '../../../api/client';
import { deliveriesKey, webhooksApi, webhooksKey } from '../../../api/webhooks';
import type { DeliveryStatus, Resend, Webhook, WebhookDelivery } from '../../../api/webhooks';
import { formatListTime } from '../../../lib/format-date';
import { messages } from '../../../messages';
import { ChevronRightIcon } from '../../../ui/icons';
import { webhookMessages as m } from './messages';
import { attemptText, deliveryState, kindOf } from './webhook-words';

const pageSize = 30;
type Filter = 'all' | 'failed' | 'queued' | 'sent';
const statuses: Record<Filter, DeliveryStatus[] | undefined> = { all: undefined, failed: ['failed', 'not_sent'], queued: ['queued'], sent: ['sent'] };

// The log reads itself again every 5 seconds from a minute before a try is due, and wakes for that when it is
// further off (while the page is on screen).
function readAgainIn(items: WebhookDelivery[] | undefined): number | false {
  const waits = (items ?? []).filter((item) => item.status === 'queued')
    .map((item) => (item.next_attempt_at ? Date.parse(item.next_attempt_at) - Date.now() - 60_000 : 0));
  return waits.length > 0 && Math.max(5000, Math.min(...waits));
}

const pageQuery = (id: string, filter: Filter, page: number) => ({
  queryKey: [...deliveriesKey(id), filter, page],
  queryFn: () => webhooksApi.deliveries(id, { status: statuses[filter], page }),
});

// useHasFailed says whether "Send all failed again" has something to send, by a read of its own (never
// from the rows on screen): every failed or unsent delivery but a test.
export function useHasFailed(id: string, reads = true): boolean {
  const failed = useQuery({ ...pageQuery(id, 'failed', 1), enabled: reads });
  return Boolean(failed.data?.items.some((item) => item.type !== 'webhook.test'));
}

function formatBody(body: string): string {
  try {
    return JSON.stringify(JSON.parse(body), null, 2);
  } catch {
    return body;
  }
}

export interface DeliveriesProps {
  hook: Webhook;
  timezone: string;
  // What the last "Send all failed again" said, which takes the focus.
  said?: string;
  // The page's own line already offers to send all failed again.
  offered: boolean;
  onResendAll: () => void;
  onResend: (body: Resend) => Promise<{ queued: number }>;
  problem?: string;
}

export function WebhookDeliveries({ hook, timezone, said, offered, onResendAll, onResend, problem }: DeliveriesProps) {
  const id = useId();
  const client = useQueryClient();
  const [filter, setFilter] = useState<Filter>('all');
  const [page, setPage] = useState(1);
  const [moved, setMoved] = useState(false);
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set());
  // Deliveries asked to be sent again, each with where it stood and when it was last tried then. A new try is
  // told by its time: the server counts tries from zero again, so their number says nothing.
  const [resent, setResent] = useState<ReadonlyMap<string, { status: DeliveryStatus; tried?: string }>>(new Map());
  const [refused, setRefused] = useState<{ row: string; text: string }>();
  const heading = useRef<HTMLHeadingElement>(null);
  const saidLine = useRef<HTMLParagraphElement>(null);
  const rows = useRef(new Map<string, HTMLButtonElement>());
  // The rows on screen stay while the next page of the same filter is on its way.
  const log = useQuery({ ...pageQuery(hook.id, filter, page), placeholderData: (previous, last) => (last?.queryKey[2] === filter ? previous : undefined),
    refetchInterval: (query) => readAgainIn(query.state.data?.items) });
  const hasFailed = useHasFailed(hook.id);

  useEffect(() => { if (said) saidLine.current?.focus(); }, [said]);
  useEffect(() => { if (moved) { setMoved(false); heading.current?.focus(); } }, [moved]);
  // What happened to a delivery may change the webhook's own line (failing, last sent, turned off).
  const seen = useRef<{ view: string; rows: string }>(undefined);
  const data = log.data;
  useEffect(() => {
    if (!data) return;
    const now = { view: `${filter}:${data.page}`, rows: data.items.map((item) => `${item.id}:${item.status}:${item.attempts}`).join() };
    if (seen.current?.view === now.view && seen.current.rows !== now.rows) {
      void client.invalidateQueries({ queryKey: webhooksKey, exact: true });
      // What failed or waits decides "Send all failed again".
      if (filter !== 'failed') void client.invalidateQueries({ queryKey: [...deliveriesKey(hook.id), 'failed', 1], exact: true });
    }
    seen.current = now;
  }, [data, filter, client, hook.id]);

  const go = (next: number) => { setPage(next); setMoved(true); };
  const toggle = (delivery: string) => setOpened((current) => {
    const next = new Set(current);
    if (!next.delete(delivery)) next.add(delivery);
    return next;
  });
  const sendAgain = async (delivery: WebhookDelivery) => {
    setRefused(undefined);
    try {
      const { queued } = await onResend({ delivery_ids: [delivery.id] });
      // Nothing queued (a sender holds it just now): the log, read again, says where it stands.
      if (queued === 0) return;
      setResent((current) => new Map(current).set(delivery.id, { status: delivery.status, tried: delivery.log.at(-1)?.at }));
      rows.current.get(delivery.id)?.focus();
    } catch (error) {
      const code = error instanceof InvalidRequestError ? error.detail?.code : undefined;
      setRefused({ row: delivery.id, text: code === 'webhook_off' ? m.offFirst : error instanceof InvalidRequestError ? error.message : m.failed });
    }
  };

  const waits = (delivery: WebhookDelivery) => {
    const mark = resent.get(delivery.id);
    return hook.enabled && mark !== undefined && delivery.log.at(-1)?.at === mark.tried && (delivery.status === 'queued' || delivery.status === mark.status);
  };
  const items = data?.items ?? [];
  const first = (page - 1) * pageSize + 1;
  return <section className="settings-card" aria-labelledby={`${id}-head`}>
    <div className="wh-log-head">
      <h2 id={`${id}-head`} ref={heading} tabIndex={-1}>{m.deliveries}</h2>
      <div>
        {hook.enabled && hasFailed && !offered && <button type="button" onClick={onResendAll}>{m.resendAll}</button>}
        <select aria-label={m.show} value={filter} onChange={(event) => { setFilter(event.target.value as Filter); setPage(1); }}>
          {(Object.keys(statuses) as Filter[]).map((each) => <option key={each} value={each}>{m.filters[each]}</option>)}
        </select>
      </div>
    </div>
    <p ref={saidLine} tabIndex={-1} role="status" className={said ? 'fields-status' : 'sr-only'}>{said && <span>{said}</span>}</p>
    {problem && <p role="alert" className="error-copy">{problem}</p>}
    <div className="settings-body settings-rows">
      {log.isError && !data ? <p role="alert" className="error-copy">{m.logFailed} <button type="button" className="link-action" onClick={() => void log.refetch()}>{m.tryAgain}</button></p>
        : !data ? <p className="empty-copy" role="status">{messages.loading}</p>
          : items.length === 0 ? <p className="empty-copy">{filter === 'all' && !hook.enabled ? m.emptyLogOff : m.emptyLog[filter]}</p>
            : <ol className="wh-log" aria-label={m.deliveries}>{items.map((delivery) => <Row key={delivery.id} delivery={delivery} timezone={timezone}
              open={opened.has(delivery.id)} waits={waits(delivery)} off={!hook.enabled}
              refused={refused?.row === delivery.id ? refused.text : undefined}
              buttonRef={(node) => { if (node) rows.current.set(delivery.id, node); else rows.current.delete(delivery.id); }}
              onToggle={() => toggle(delivery.id)} onSendAgain={() => void sendAgain(delivery)} />)}</ol>}
    </div>
    {data && (page > 1 || data.has_more) && <nav className="pagination" aria-label={m.deliveries}>
      <button type="button" disabled={page <= 1 || log.isPlaceholderData} onClick={() => go(page - 1)}>{m.newer}</button>
      <span>{m.range(first, first + items.length - 1)}</span>
      <button type="button" disabled={!data.has_more || log.isPlaceholderData} onClick={() => go(page + 1)}>{m.older}</button>
    </nav>}
    <p className="help">{m.kept}</p>
  </section>;
}

function Row({ delivery, timezone, open, waits, off, refused, buttonRef, onToggle, onSendAgain }: {
  delivery: WebhookDelivery; timezone: string; open: boolean; waits: boolean; off: boolean; refused?: string;
  buttonRef: Ref<HTMLButtonElement>; onToggle: () => void; onSendAgain: () => void;
}) {
  const id = useId();
  const state = waits ? { tone: 'new', text: m.waiting } : deliveryState(delivery, timezone);
  const time = formatListTime(delivery.created_at, timezone);
  const about = delivery.conversation?.ref;
  // Waiting for the first try, there is nothing to send again yet.
  const again = !off && !waits && !(delivery.status === 'queued' && delivery.attempts === 0);
  return <li>
    <button ref={buttonRef} type="button" aria-expanded={open} aria-controls={open ? id : undefined} onClick={onToggle}>
      <ChevronRightIcon />
      <span className="wh-what">{kindOf(delivery)}{about && <> <small>{about}</small></>}</span>
      <span className="wh-state" data-state={state.tone}>{state.text}</span>
      <time dateTime={delivery.created_at}>{time}</time>
    </button>
    {open && <div id={id} className="wh-open" role="group" aria-label={`${kindOf(delivery)}${about ? ` ${about}` : ''}, ${time}`}>
      {waits && <p role="status">{m.resent}</p>}
      {refused && <p role="alert" className="error-copy">{refused}</p>}
      {(again || delivery.conversation) && <div className="button-row">
        {again && <button type="button" onClick={onSendAgain}>{m.sendAgain}</button>}
        {delivery.conversation && <a className="button" href={`/conversations/${delivery.conversation.id}`}>{m.openConversation(delivery.conversation.ref)}</a>}
      </div>}
      {delivery.log.length > 0 && <div>
        <h3>{m.tries}</h3>
        <ol className="wh-tries">{delivery.log.map((attempt, at) => <li key={at}>
          <span>{attemptText(attempt)}</span>
          <time dateTime={attempt.at}>{formatListTime(attempt.at, timezone)}</time>
        </li>)}</ol>
      </div>}
      <div>
        <h3>{m.whatWasSent}</h3>
        {delivery.body === null ? <p className="muted-copy" data-quiet="state">{m.notWritten}</p>
          : <pre className="wh-body" tabIndex={0} role="region" aria-label={m.whatWasSent}>{formatBody(delivery.body)}</pre>}
      </div>
    </div>}
  </li>;
}
