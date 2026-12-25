import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import { createRef } from 'react';
import type { MutableRefObject } from 'react';
import { vi } from 'vitest';
import type { AIProcedure, AIProcedureSuggestionEstimate, AIProcedureSuggestionRun } from '../../../api/ai-procedures';
import type { AILookupServer, AILookupTool } from '../../../api/ai-lookups';
import type { AISettings } from '../../../api/ai';
import { PermissionsContext } from '../../../lib/permissions-context';
import { settings, slot } from '../ai-fixtures';
import { SettingsEditsProvider } from '../settings-edits';
import { ProceduresPanel } from './procedures-panel';

// Builders and a stand-in server for the tests of Settings → Built-in AI → Procedures.
export const serverID = '77777777-7777-4777-8777-777777777777';
export const at = '2026-12-24T10:00:00Z';
export const pid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;

export function lookupTool(change: Partial<AILookupTool> = {}): AILookupTool {
  return { name: 'get_order', title: 'Get order', description: 'An order.', arguments: [{ name: 'email', type: 'string', required: true }], read_only: true, fingerprint: 'f1', allowed: true,
    customer_argument: 'email', any_customer: false, changed_at: null, blocked_reason: null, ...change };
}

export function lookupServer(tools: AILookupTool[] = [lookupTool()], change: Partial<AILookupServer> = {}): AILookupServer {
  return { id: serverID, label: 'Orders', url: 'https://mcp.orders.acme.com/mcp', auth_kind: 'bearer', header_name: null, credential_hint: 'ab12', enabled: true, check_status: 'ok', check_error_code: null,
    checked_at: at, created_at: at, calls_30d: 0, failed_30d: 0, tools, ...change };
}

export function procedure(change: Partial<AIProcedure> = {}): AIProcedure {
  return { id: pid(1), name: 'Refund request', use_when: 'The customer wants their money back.', steps: '1. Look up the order.', hand_off_when: '', tools: [], version: 1, live_version: null,
    numbers_30d: { drafts: 0, sent: 0, corrected: 0, handed_off: 0, resolved: 0, cost_micro_usd: null }, last_replay: null, last_change: null, created_at: at, updated_at: at, deleted_at: null, purges_at: null,
    origin: 'person', needs_confirmation: false, warnings: [], source_conversations: [], ...change };
}

export function suggestionEstimate(change: Partial<AIProcedureSuggestionEstimate> = {}): AIProcedureSuggestionEstimate {
  return { conversations: 200, available: 640, min_conversations: 20, enough: true, max_suggestions: 8, calls: 9, estimate_micro_usd: 600_000, billed_to: 'server', provider_label: 'Anthropic',
    model: 'claude-haiku-5-5', allowance_left_micro_usd: null, allowance_short: false, minutes: 3, ...change };
}

export function suggestionRun(change: Partial<AIProcedureSuggestionRun> = {}): AIProcedureSuggestionRun {
  return { id: pid(70), state: 'running', trigger: 'manual', conversations: 200, conversations_read: 0, kinds: 0, written: 0, error_code: null, estimate_micro_usd: 600_000, cost_micro_usd: null,
    minutes_left: 2, requested_by: null, created_at: at, finished_at: null, ...change };
}

const trialModel = { source: 'server', provider_id: null, provider_label: 'Colliedesk AI', model: 'claude-haiku-5-5', calls: 600, micro_usd: 4_100_000 };
// What trying procedures on past conversations would cost.
const trialEstimate = { knowledge: 'as_of_reply', purpose: 'procedures', skipped_checked: 0, requested_size: 200, sample_size: 200, available: 612, resolved: 700, capped_to: null, enough_replies: true, min_replies: 20,
  allowance_short: null, calls: 600, estimate_micro_usd: 4_100_000, recipients: [{ role: 'draft_and_judge', ...trialModel }], allowance: null, minutes: 14, draft: trialModel, judge: trialModel, sorting: null, per_model: [], sample_of: null, procedure_sources_left_out: 0 };

export interface Sent { method: string; path: string; body: unknown; key: string | null }

interface Desk {
  items?: AIProcedure[];
  trashed?: AIProcedure[];
  servers?: AILookupServer[];
  limit?: number;
  liveLimit?: number;
  // The newest run of suggestions from history, and what starting one would do.
  suggestion?: AIProcedureSuggestionRun | null;
  estimate?: AIProcedureSuggestionEstimate;
  answer?: (sent: Sent) => Response | undefined | Promise<Response | undefined>;
}

export const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
export const refused = (code: string, message: string, status = 409) => json({ error: { code, message } }, status);

// desk stands in for the server: it keeps the procedures and changes them as the contract says.
export function desk({ items = [], trashed = [], servers = [], limit = 50, liveLimit = 20, suggestion = null, estimate = suggestionEstimate(), answer }: Desk = {}) {
  const state = { items: [...items], trashed: [...trashed], suggestion };
  const sent: Sent[] = [];
  let tick = 0;
  const stamp = () => new Date(Date.parse(at) + ++tick * 1000).toISOString();
  const find = (id: string) => state.items.find((item) => item.id === id) ?? state.trashed.find((item) => item.id === id);
  const keep = (next: AIProcedure) => { state.items = state.items.map((item) => (item.id === next.id ? next : item)); return next; };
  vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => {
    const url = new URL(input, 'http://desk.test');
    const request: Sent = { method: init?.method ?? 'GET', path: url.pathname + url.search, body: init?.body ? JSON.parse(String(init.body)) : undefined,
      key: new Headers(init?.headers).get('Idempotency-Key') };
    if (request.method !== 'GET') sent.push(request);
    const own = await answer?.(request);
    if (own) return own;
    const path = url.pathname;
    if (path === '/api/v1/ai/lookup-servers') return json({ servers, server_limit: 5, tool_limit: 10, can_store_credentials: true, allowed_tools: servers.flatMap((s) => s.tools).filter((t) => t.allowed).length });
    if (path === '/api/v1/ai/backtests/estimate') return json(trialEstimate);
    if (path === '/api/v1/ai/procedures' && request.method === 'GET') return json({ items: url.searchParams.get('trash') ? state.trashed : state.items, limit, live_limit: liveLimit, suggestion: state.suggestion });
    if (path === '/api/v1/ai/procedures/suggestions/estimate') return json(estimate);
    if (path === '/api/v1/ai/procedures/suggestions') {
      state.suggestion = suggestionRun({ conversations: estimate.conversations });
      return json(state.suggestion, 201);
    }
    if (path.startsWith('/api/v1/ai/procedures/suggestions/')) {
      state.suggestion = { ...state.suggestion!, state: 'cancelled', minutes_left: null, finished_at: at };
      return json(state.suggestion);
    }
    if (path === '/api/v1/ai/procedures') {
      const body = request.body as Partial<AIProcedure> & { tools?: { server_id: string; tool: string }[] };
      const made = procedure({ id: pid(90 + tick), name: body.name, use_when: body.use_when, steps: body.steps, hand_off_when: body.hand_off_when ?? '',
        tools: (body.tools ?? []).map((t) => ({ ...t, server_label: 'Orders', title: 'Get order', available: true, unavailable_reason: null })), updated_at: stamp() });
      state.items = [...state.items, made];
      return json(made, 201);
    }
    const restoreVersion = /^\/api\/v1\/ai\/procedures\/([^/]+)\/versions\/(\d+)\/restore$/.exec(path);
    if (restoreVersion) {
      const current = find(restoreVersion[1]!)!;
      return json(keep({ ...current, version: current.version + 1, updated_at: stamp() }));
    }
    const match = /^\/api\/v1\/ai\/procedures\/([^/]+)(\/restore|\/versions|\/drafts)?$/.exec(path);
    if (!match) return json({ error: { code: 'not_found', message: 'no' } }, 404);
    const current = find(match[1]!);
    if (!current) return json({ error: { code: 'not_found', message: 'no' } }, 404);
    if (match[2] === '/versions') return json({ items: [], next_before_version: null });
    if (match[2] === '/drafts') return json({ items: [], next_before: null });
    if (match[2] === '/restore') {
      const back = { ...current, deleted_at: null, purges_at: null, live_version: null, updated_at: stamp() };
      state.trashed = state.trashed.filter((item) => item.id !== back.id);
      state.items = [...state.items, back];
      return json(back);
    }
    if (request.method === 'GET') return json(current);
    if (request.method === 'DELETE') {
      state.items = state.items.filter((item) => item.id !== current.id);
      state.trashed = [{ ...current, live_version: null, deleted_at: at, purges_at: '2027-01-23T10:00:00Z', updated_at: stamp() }, ...state.trashed];
      return new Response(null, { status: 204 });
    }
    const change = request.body as { live?: boolean; name?: string; use_when?: string; steps?: string; hand_off_when?: string };
    const edited = ['name', 'use_when', 'steps', 'hand_off_when', 'tools'].some((key) => key in change);
    let next = { ...current, updated_at: stamp() };
    if (edited) {
      next = { ...next, ...(change.name !== undefined && { name: change.name }), ...(change.use_when !== undefined && { use_when: change.use_when }),
        ...(change.steps !== undefined && { steps: change.steps }), ...(change.hand_off_when !== undefined && { hand_off_when: change.hand_off_when }), version: current.version + 1 };
    }
    if (change.live === true) next.live_version = next.version;
    if (change.live === false) next.live_version = null;
    return json(keep(next));
  }));
  return { state, sent };
}

export interface PanelOptions {
  permissions?: string[];
  value?: AISettings;
  onOpenProviders?: () => void;
  onOpenFeatures?: () => void;
  onOpenLookups?: () => void;
}

export const everything = ['ai_assist:read', 'ai_settings:read', 'ai_settings:update', 'conversations:read'];
export const draftsOn = (level: 'suggest' | 'auto' = 'suggest') => settings({ server: { kind: 'anthropic', label: 'Colliedesk AI', models: {} },
  slots: [slot(), slot({ slot: 'draft', enabled: true, default_level: level })] });

export function renderPanel({ permissions = everything, value = draftsOn(), onOpenProviders = vi.fn(), onOpenFeatures = vi.fn(), onOpenLookups = vi.fn() }: PanelOptions = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(['me'], { id: 'me', timezone: 'UTC', workspace: { sandbox: false } });
  const leaveRef = createRef() as MutableRefObject<(() => boolean) | undefined>;
  const view = render(<QueryClientProvider client={client}><PermissionsContext.Provider value={permissions}><SettingsEditsProvider>
    <ProceduresPanel settings={value} timezone="UTC" leaveRef={leaveRef} onOpenProviders={onOpenProviders} onOpenFeatures={onOpenFeatures} onOpenLookups={onOpenLookups} />
  </SettingsEditsProvider></PermissionsContext.Provider></QueryClientProvider>);
  return { ...view, client, leaveRef, onOpenProviders, onOpenFeatures, onOpenLookups };
}
