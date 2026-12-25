import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';
import { aiSettingsSchema } from '../../api/ai';
import type { AIEvent } from '../../api/ai';
import { History } from './ai-history-panel';

const event = (kind: AIEvent['kind'], detail: Record<string, unknown>, index: number): AIEvent => ({
  id: `00000000-0000-4000-8000-00000000000${index}`, kind, actor_agent_id: null, actor_name: 'Ada', via_token: false,
  provider_id: null, provider_label: null, slot: null, detail, created_at: '2026-12-24T10:00:00Z',
});

test('every change to a lookup server reads as a sentence', () => {
  render(<History timezone="UTC" events={[
    event('lookup_server_added', { label: 'Billing' }, 1),
    event('lookup_server_changed', { label: 'Billing', from: { label: 'Billing', enabled: true }, to: { label: 'Billing', enabled: false } }, 2),
    event('lookup_server_changed', { label: 'Invoices', from: { label: 'Billing', enabled: false }, to: { label: 'Invoices', enabled: true } }, 3),
    event('lookup_credential_changed', { label: 'Billing', from_hint: 'ab12', to_hint: 'cd34' }, 4),
    event('lookup_tools_changed', { label: 'Billing', allowed: ['get_plan', 'list_invoices'], stopped: ['get_order'] }, 5),
    event('lookup_tools_changed', { label: 'Billing', allowed: [], stopped: ['get_plan'], reason: 'changed' }, 6),
    event('lookup_tools_changed', { label: 'Billing', allowed: [], stopped: ['get_plan'], reason: 'not_offered' }, 7),
    event('lookup_server_removed', { label: 'Billing' }, 8),
    event('automatic_limits_changed', { from: { per_day: 300, per_minute: 30, draft_per_day: 100, lookup_per_day: 200 }, to: { per_day: 300, per_minute: 30, draft_per_day: 100, lookup_per_day: 50 } }, 9),
  ]} />);
  const lines = screen.getAllByRole('listitem').map((item) => item.querySelector('span')?.textContent);
  expect(lines).toEqual([
    'Ada added the MCP server Billing',
    'Ada turned off lookups in Billing',
    'Ada renamed the MCP server Billing to Invoices and turned on lookups in Invoices',
    'Ada changed the key of the MCP server Billing (••••ab12 → ••••cd34)',
    'Ada let AI use get_plan, list_invoices in Billing and stopped AI using get_order in Billing',
    'Colliedesk stopped using get_plan in Billing: it changed since it was allowed',
    'Colliedesk stopped using get_plan in Billing: the server no longer offers it',
    'Ada deleted the MCP server Billing',
    'Ada changed Lookups a day from 200 to 50',
  ]);
});

test('turning a procedure on or off reads as a sentence', () => {
  render(<History timezone="UTC" events={[
    event('procedure_live', { name: 'Refund request', version: 4 }, 1),
    event('procedure_off', { name: 'Refund request' }, 2),
  ]} />);
  expect(screen.getAllByRole('listitem').map((item) => item.querySelector('span')?.textContent)).toEqual([
    'Ada made Refund request live, version 4',
    'Ada turned off Refund request',
  ]);
});

test('the settings are read with a procedure in their history', () => {
  expect(aiSettingsSchema.shape.events.safeParse([event('procedure_live', { name: 'Refund request', version: 4 }, 1), event('procedure_off', { name: 'Refund request' }, 2)]).success).toBe(true);
});

test('asking AI to suggest procedures reads as a sentence, and an import that started it names nobody', () => {
  render(<History timezone="UTC" events={[
    event('procedure_suggestions_confirmed', { trigger: 'manual', conversations: 200, estimate_micro_usd: 600000 }, 1),
    { ...event('procedure_suggestions_confirmed', { trigger: 'import', conversations: 1, estimate_micro_usd: 40000 }, 2) },
  ]} />);
  expect(screen.getAllByRole('listitem').map((item) => item.querySelector('span')?.textContent)).toEqual([
    'Ada asked AI to suggest procedures from 200 conversations',
    'AI started suggesting procedures from 1 conversation after an import',
  ]);
});
