import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { Webhook, WebhookEventType } from '../../../api/webhooks';
import { formatDate } from '../../../lib/format-date';
import { ChevronLeftIcon } from '../../../ui/icons';
import { RowMenu } from '../row-menu';
import { webhookMessages as m } from './messages';
import { stateOf } from './webhook-words';
import type { State } from './webhook-words';

// What the page's line says after something was done, or asks before it is.
export type Note =
  | { kind: 'sending' }
  | { kind: 'tested'; answer: State }
  | { kind: 'off' }
  | { kind: 'on' }
  | { kind: 'ask-off' }
  | { kind: 'ask-delete' }
  | { kind: 'refused'; text: string };

const allEvents: WebhookEventType[] = ['conversation.created', 'conversation.assigned', 'conversation.status_changed', 'conversation.customer_replied'];

function sentWhen(events: WebhookEventType[]): string {
  const words = allEvents.filter((event) => events.includes(event)).map((event) => m.eventWords[event]).join(', ');
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export interface WebhookPageProps {
  hook: Webhook;
  timezone: string;
  note?: Note;
  busy: boolean;
  // Without reading conversations and messages there is no editing, turning on or off, or log.
  locked: boolean;
  onTest: () => void;
  onEdit: () => void;
  onSecret: () => void;
  onTurnOn: () => void;
  onTurnOff: () => void;
  // The confirmed turn off and delete.
  onConfirmOff: () => void;
  onAskDelete: () => void;
  onDelete: () => void;
  onCancel: () => void;
  // The note's own "Send all failed again", when something failed or was never sent.
  onResendAll?: () => void;
  children?: ReactNode;
}

// WebhookPage is one webhook: how it goes and what it is set to, with its log (children) after it.
export function WebhookPage({ hook, timezone, note, busy, locked, onTest, onEdit, onSecret, onTurnOn, onTurnOff, onConfirmOff, onAskDelete, onDelete, onCancel, onResendAll, children }: WebhookPageProps) {
  const title = useRef<HTMLHeadingElement>(null);
  const address = useRef<HTMLDivElement>(null);
  const why = useId();
  const menu = useRef<HTMLButtonElement>(null);
  const line = useRef<HTMLParagraphElement>(null);
  const problem = useRef<HTMLParagraphElement>(null);
  const described = locked ? why : undefined;
  const [scrolls, setScrolls] = useState(false);
  // A question about to be answered holds the focus instead of the title.
  const asked = useRef(note?.kind === 'ask-off' || note?.kind === 'ask-delete');
  useEffect(() => { if (!asked.current) title.current?.focus(); }, []);
  // The control that turned it on or off is gone by now, so what came of it takes the focus; a refusal does
  // when the control it answers is gone.
  useEffect(() => {
    if (note?.kind === 'on' || note?.kind === 'off') line.current?.focus();
    else if (note?.kind === 'refused' && document.activeElement === document.body) problem.current?.focus();
  }, [note?.kind]);
  const cancel = () => { menu.current?.focus(); onCancel(); };
  useLayoutEffect(() => {
    const measure = () => { const box = address.current; setScrolls(Boolean(box && box.scrollHeight > box.clientHeight + 1)); };
    measure();
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  }, [hook.url]);

  const state = stateOf(hook, timezone);
  const since = hook.off_at ? formatDate(hook.off_at, timezone) : '';
  const said = note?.kind === 'sending' || note?.kind === 'tested' || note?.kind === 'off' || note?.kind === 'on';
  return <><section className="settings-card" aria-label={m.title}>
    <a className="wh-back" href="/settings/webhooks"><ChevronLeftIcon />{m.all}</a>
    <div className="wh-top">
      <div><h2 ref={title} tabIndex={-1}>{hook.name}</h2><span className="wh-state" data-state={state.tone}>{state.text}</span></div>
      <div className="wh-acts">
        {hook.enabled ? <button type="button" onClick={onTest}>{m.sendTest}</button>
          : <button type="button" className="primary-action" disabled={busy || locked} aria-describedby={described} onClick={onTurnOn}>{m.turnOn}</button>}
        <button type="button" disabled={locked} aria-describedby={described} onClick={onEdit}>{m.edit}</button>
        <RowMenu buttonRef={menu} label={hook.name} items={[
          { key: 'secret', label: m.newSecret, onSelect: onSecret },
          ...(hook.enabled && !locked ? [{ key: 'off', label: m.turnOff, onSelect: onTurnOff }] : []),
          { key: 'delete', label: m.remove, danger: true, onSelect: onAskDelete },
        ]} />
      </div>
    </div>
    {locked && <p id={why} className="muted-copy" data-quiet="state">{m.needsReading}</p>}
    {/* The line stays in the page, so a screen reader hears each new one. */}
    <p ref={line} tabIndex={-1} role="status" className={said ? 'fields-status' : 'sr-only'}>
      {note?.kind === 'sending' && <span>{m.waitingAnswer}</span>}
      {note?.kind === 'tested' && <span className="wh-state" data-state={note.answer.tone}>{note.answer.text}</span>}
      {note?.kind === 'off' && <><span>{m.saidOff}</span> <button type="button" disabled={busy} onClick={onTurnOn}>{m.turnOn}</button></>}
      {note?.kind === 'on' && <><span>{m.saidOn}</span> {onResendAll && <button type="button" onClick={onResendAll}>{m.resendAll}</button>}</>}
    </p>
    {note?.kind === 'refused' && <p ref={problem} tabIndex={-1} role="alert" className="error-copy">{note.text}</p>}
    {!hook.enabled && hook.off_reason === 'failing' && <p className="warning-note"><b>{m.failingTitle}</b> {m.failingBody(since)}</p>}
    {!hook.enabled && hook.off_reason === 'gone' && <p className="warning-note"><b>{m.goneTitle}</b> {m.goneBody(since)}</p>}
    {!hook.enabled && hook.off_reason === 'restored' && <p className="warning-note"><b>{m.restoredTitle}</b> {m.restoredBody}</p>}
    {note?.kind === 'ask-off' && <div className="import-confirm" role="group" aria-label={m.askOffName(hook.name)}>
      <p>{m.askOff(hook.name, hook.waiting)}</p>
      <div className="button-row"><button type="button" disabled={busy} onClick={onConfirmOff}>{m.turnOff}</button><button type="button" className="ghost" autoFocus onClick={cancel}>{m.cancel}</button></div>
    </div>}
    {note?.kind === 'ask-delete' && <div className="import-confirm" role="group" aria-label={m.askDeleteName(hook.name)}>
      <p>{m.askDelete}</p>
      <div className="button-row"><button type="button" className="danger-action" disabled={busy} onClick={onDelete}>{m.deleteWebhook}</button><button type="button" className="ghost" autoFocus onClick={cancel}>{m.cancel}</button></div>
    </div>}
    <div className="settings-body settings-rows">
      <dl className="wh-facts">
        <div><dt>{m.addressTerm}</dt><dd>
          <div ref={address} className="wh-full" {...(scrolls ? { tabIndex: 0, role: 'region', 'aria-label': m.addressTerm } : {})}>{hook.url}</div>
        </dd></div>
        <div><dt>{m.sentWhen}</dt><dd>{sentWhen(hook.events)}</dd></div>
        <div><dt>{m.messageText}</dt><dd>{hook.include_message && hook.events.includes('conversation.customer_replied') ? m.textIncluded : m.textNotIncluded}</dd></div>
      </dl>
    </div>
  </section>{children}</>;
}
