import { render, screen, within } from '@testing-library/react';
import { beforeAll, expect, test } from 'vitest';
import type { Conversation, Generated, Message } from '../../api/schemas';
import { PermissionsContext } from '../../lib/permissions-context';
import { TimelinePanel } from './timeline-panel';
import { ruleEventPart } from './rule-events';

// The line loads from its own chunk; start with it there, as a conversation a rule ran on does.
beforeAll(async () => { ruleEventPart.preload(); await import('./rule-event-line'); await ruleEventPart.ready(); });

type Run = Generated<'ArrivalRuleRun'>;
const ruleId = '77777777-7777-4777-8777-777777777777';
const base = { reply_number: null, conversation_id: '11111111-1111-4111-8111-111111111111', author_agent_id: null, author_name: null, body_html: null, origin: null,
  attachments: [], cc: [], delivery: null, agent_token: null, ai_draft_id: null, ai_draft_outcome: null, ai_draft_source: null, drafted_by: null, agent_request_id: null };
const first: Message = { ...base, id: '22222222-2222-4222-8222-222222222222', kind: 'incoming', body: 'Invoice charged twice.', created_at: '2026-12-01T10:24:00Z',
  email: { from: 'maria@globex.com', authentication: 'pass', attachments: [], original_attachment_id: null } };
const reply: Message = { ...base, id: '33333333-3333-4333-8333-333333333333', kind: 'outgoing', body: 'On it.', created_at: '2026-12-01T11:00:00Z', email: null };
const thread: Conversation = { latest_reply_number: 0, help_center: null, id: '11111111-1111-4111-8111-111111111111', contact_id: '44444444-4444-4444-8444-444444444444',
  contact_name: 'Maria', subject: 'Invoice', status: 'pending', priority: 'high', assignee_id: null, tags: [],
  channel: 'email', origin: null, created_at: '2026-12-01T10:24:00Z', updated_at: '2026-12-01T10:24:00Z' };
const matched: Run = { rule_id: ruleId, name: 'Billing → Ana', at: '2026-12-01T10:24:01Z', outcome: 'applied', skipped: [], applied: [
  { action: 'assign', agent: { id: '55555555-5555-4555-8555-555555555555', name: 'Ana Lima' } },
  { action: 'add_tags', tags: [{ id: '66666666-6666-4666-8666-666666666661', name: 'billing' }, { id: '66666666-6666-4666-8666-666666666662', name: 'vip' }] },
  { action: 'priority', priority: 'high' }, { action: 'status', status: 'pending' }] };

const lineOf = (text: RegExp) => screen.getByText(text).closest('p') as HTMLElement;

test('the rule that matched is one line right after the message that opened the conversation, named and linked to the rule', () => {
  render(<TimelinePanel conversation={{ ...thread, arrival_rules: [matched], last_status_change: { to: 'pending', at: matched.at, by: 'rule', name: matched.name } }}
    items={[first, reply]} timezone="UTC" />);
  const line = lineOf(/assigned Ana Lima/);
  expect(line).toHaveTextContent('Rule Billing → Ana assigned Ana Lima, added billing and vip, set priority High and status Pending');
  expect(within(line).getByRole('link', { name: 'Billing → Ana' })).toHaveAttribute('href', `/settings/rules?rule=${ruleId}`);
  expect(line.querySelector('time')).toHaveAttribute('datetime', matched.at);
  // Between the customer's message and the reply.
  const [opened, answered] = screen.getAllByRole('article');
  expect(opened.compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(line.compareDocumentPosition(answered) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  // The status the rule set is said by the rule's line, not by a second status line.
  expect(document.querySelectorAll('.status-event')).toHaveLength(1);
});

test('a failed rule, then the one that matched; a skipped assign is its own line; no link without access to rules', () => {
  const failed: Run = { rule_id: '88888888-8888-4888-8888-888888888888', name: 'VIP domains', at: '2026-12-01T10:24:01Z', outcome: 'failed', applied: [], skipped: [] };
  const skipped: Run = { rule_id: ruleId, name: 'Ex-team: Bao', at: '2026-12-01T10:24:02Z', outcome: 'applied', applied: [],
    skipped: [{ action: 'assign', reason: 'agent_inactive', agent: { id: '55555555-5555-4555-8555-555555555556', name: 'Bao Nguyen' } }] };
  render(<PermissionsContext.Provider value={['conversations:read', 'messages:read']}>
    <TimelinePanel conversation={{ ...thread, arrival_rules: [failed, skipped] }} items={[first]} timezone="UTC" />
  </PermissionsContext.Provider>);
  const lines = [...document.querySelectorAll('.rule-event')];
  expect(lines.map((line) => line.querySelector('span')?.textContent)).toEqual(['Rule VIP domains failed and was skipped', 'Rule Ex-team: Bao matched and changed nothing']);
  expect(lines[1]).toHaveTextContent('Skipped: assign to Bao Nguyen, who is deactivated');
  expect(screen.queryByRole('link', { name: 'VIP domains' })).toBeNull();
});

test('a rule that moved it to Spam says so; a rule removed for good is named without a link', () => {
  const spam: Run = { rule_id: null, name: 'Newsletters to Spam', at: '2026-12-01T10:24:01Z', outcome: 'applied', skipped: [], applied: [{ action: 'status', status: 'spam' }] };
  render(<TimelinePanel conversation={{ ...thread, arrival_rules: [spam] }} items={[first]} timezone="UTC" />);
  expect(lineOf(/Newsletters to Spam/)).toHaveTextContent('Rule Newsletters to Spam moved it to Spam');
  expect(within(lineOf(/Newsletters to Spam/)).queryByRole('link')).toBeNull();
});

test('no rule ran: no line', () => {
  render(<TimelinePanel conversation={thread} items={[first]} timezone="UTC" />);
  expect(document.querySelector('.rule-event')).toBeNull();
});
