import { useEffect, useId, useRef } from 'react';
import type { Webhook, WebhookList } from '../../../api/webhooks';
import { selfHostGuide } from '../../../lib/self-host-guide';
import { RowMenu } from '../row-menu';
import { webhookMessages as m } from './messages';
import { stateOf } from './webhook-words';

export interface WebhooksListProps {
  data: WebhookList;
  timezone: string;
  // Without reading conversations and messages there is no adding, editing, or turning on or off.
  locked: boolean;
  // What was said last (a deleted webhook, a gone one); a new one takes the focus.
  said?: string;
  // The row to put the focus on, once it is drawn.
  focusRow?: string;
  onFocused: () => void;
  onAdd: () => void;
  onOpen: (hook: Webhook) => void;
  onTest: (hook: Webhook) => void;
  onEdit: (hook: Webhook) => void;
  onTurnOn: (hook: Webhook) => void;
  onTurnOff: (hook: Webhook) => void;
  onDelete: (hook: Webhook) => void;
}

export function WebhooksList({ data, timezone, locked, said, focusRow, onFocused, onAdd, onOpen, onTest, onEdit, onTurnOn, onTurnOff, onDelete }: WebhooksListProps) {
  const id = useId();
  const list = useRef<HTMLOListElement>(null);
  const status = useRef<HTMLParagraphElement>(null);
  const { items, limit, can_store_secrets: canStore } = data;
  const full = items.length >= limit;

  useEffect(() => { if (said) status.current?.focus(); }, [said]);
  useEffect(() => {
    if (!focusRow) return;
    const row = list.current?.querySelector<HTMLElement>(`[data-hook="${focusRow}"] .fields-main`);
    if (!row) return;
    row.focus();
    onFocused();
  }, [focusRow, items, onFocused]);

  const why = locked ? `${id}-locked` : undefined;
  const add = <button type="button" className="primary-action" disabled={locked || full || !canStore} aria-describedby={why ?? (full ? `${id}-head` : undefined)} onClick={onAdd}>{m.add}</button>;
  const empty = items.length === 0 && canStore;
  return <section className="settings-card" aria-label={m.title}>
    {!canStore && <p className="notice" data-quiet="state"><span>{m.noKeys}</span>{' '}
      <a href={selfHostGuide('environment-variables.md', 'variables')} target="_blank" rel="noopener noreferrer">{m.noKeysGuide}</a></p>}
    {locked && <p id={why} className="muted-copy" data-quiet="state">{m.needsReading}</p>}
    {!empty && <div className="fields-head">
      <span id={`${id}-head`}>{items.length === 0 ? m.none : full ? m.full(items.length, limit) : m.count(items.length)}</span>
      {add}
    </div>}
    <p ref={status} tabIndex={-1} role="status" className={said ? 'fields-status' : 'sr-only'}>{said && <span>{said}</span>}</p>
    {(empty || items.length > 0) && <div className="settings-body settings-rows">
      {empty ? <div className="fields-empty">
        <h2>{m.emptyTitle}</h2>
        <p>{m.emptyBody}</p>
        <div className="button-row">{add}<a className="button" href={m.docsURL} target="_blank" rel="noopener noreferrer">{m.howItWorks}</a></div>
      </div> : <ol ref={list} className="fields-list">{items.map((hook) => {
        const state = stateOf(hook, timezone);
        const stateId = `${id}-state-${hook.id}`;
        return <li className="fields-row wh-row" key={hook.id} data-hook={hook.id}>
          <button type="button" className="fields-main" aria-label={m.open(hook.name)} aria-describedby={stateId} onClick={() => onOpen(hook)}>
            <span className="fields-name">{hook.name}</span>
            <span className="wh-url" title={hook.url}>{hook.url}</span>
          </button>
          <span className="wh-state" data-state={state.tone} id={stateId}>{state.text}</span>
          {hook.enabled
            ? <RowMenu label={hook.name} items={[
              { key: 'test', label: m.sendTest, onSelect: () => onTest(hook) },
              ...(locked ? [] : [{ key: 'edit', label: m.edit, onSelect: () => onEdit(hook) }, { key: 'off', label: m.turnOff, onSelect: () => onTurnOff(hook) }]),
              { key: 'delete', label: m.remove, danger: true, onSelect: () => onDelete(hook) },
            ]} />
            : <button type="button" aria-label={m.turnOnName(hook.name)} disabled={locked} aria-describedby={why} onClick={() => onTurnOn(hook)}>{m.turnOn}</button>}
        </li>;
      })}</ol>}
    </div>}
  </section>;
}
