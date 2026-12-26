import type { Webhook, WebhookAttempt, WebhookDelivery } from '../../../api/webhooks';
import { formatDate, formatListTime } from '../../../lib/format-date';
import { webhookMessages as m } from './messages';

// What a webhook, a delivery and one try of it say, in the words of the design (#336).

export type Tone = 'ok' | 'bad' | 'off' | 'new';
export interface State { tone: Tone; text: string }

const offText = { person: m.off, failing: m.offFailing, gone: m.offGone, restored: m.offRestored };

// stateOf is the first line that is true.
export function stateOf(hook: Webhook, timezone: string): State {
  if (!hook.enabled) return { tone: 'off', text: offText[hook.off_reason ?? 'person'] };
  if (hook.failing_since) return { tone: 'bad', text: m.failingSince(formatDate(hook.failing_since, timezone), hook.waiting) };
  if (hook.last_success_at) return { tone: 'ok', text: m.working(formatListTime(hook.last_success_at, timezone)) };
  return { tone: 'new', text: m.nothingSent };
}

const arrived = (attempt: WebhookAttempt) => !attempt.error && attempt.code !== null && attempt.code >= 200 && attempt.code < 300;

// attemptText is one try: what the address answered, with how long it took unless timed is false.
export function attemptText(attempt: WebhookAttempt, timed = true): string {
  if (attempt.error) return m.errors[attempt.error];
  if (attempt.code === null) return m.errors.unreachable;
  return `${m.answered(attempt.code)}${timed ? m.inMs(attempt.ms) : ''}`;
}

// testText is the answer to a test: said as arrived, or with what to do about it.
export function testText(delivery: WebhookDelivery): State {
  const last = delivery.log.at(-1);
  if (!last || last.error === 'internal') return { tone: 'bad', text: m.testNotSent };
  return arrived(last) ? { tone: 'ok', text: m.arrived(attemptText(last)) } : { tone: 'bad', text: m.notArrived(attemptText(last)) };
}

export const kindOf = (delivery: WebhookDelivery) => m.kinds[delivery.type] ?? delivery.type;

// deliveryState is where one delivery stands.
export function deliveryState(delivery: WebhookDelivery, timezone: string): State {
  const last = delivery.log.at(-1);
  switch (delivery.status) {
    case 'sent': return { tone: 'ok', text: m.sentOk(last?.code ?? null) };
    case 'failed': return { tone: 'bad', text: delivery.reason === 'gone' ? m.failedGone : m.failedAfter(delivery.attempts) };
    case 'not_sent': return { tone: 'off', text: m.notSent[delivery.reason === 'turned_off' || delivery.reason === 'workspace_locked' || delivery.reason === 'restored' ? delivery.reason : 'expired'] };
    case 'queued':
      if (!last || delivery.attempts === 0 || !delivery.next_attempt_at) return { tone: 'new', text: m.waiting };
      return { tone: 'bad', text: m.retrying(attemptText(last, false), formatListTime(delivery.next_attempt_at, timezone)) };
  }
}
