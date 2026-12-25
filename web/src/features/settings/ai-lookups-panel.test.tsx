import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import type { AILookupServer, AILookupTool } from '../../api/ai-lookups';
import { PermissionsContext } from '../../lib/permissions-context';
import { settings } from './ai-fixtures';
import { LookupsPanel } from './ai-lookups-panel';
import { AIPage } from './ai-page';

const serverID = '77777777-7777-4777-8777-777777777777';

function tool(change: Partial<AILookupTool> = {}): AILookupTool {
  return { name: 'get_subscription', title: 'Get subscription', description: 'Returns the plan of a customer.', arguments: [{ name: 'email', type: 'string', required: true }], read_only: true,
    fingerprint: 'f1', allowed: false, customer_argument: null, any_customer: false, changed_at: null, blocked_reason: null, ...change };
}

function lookupServer(change: Partial<AILookupServer> = {}): AILookupServer {
  return { id: serverID, label: 'Billing', url: 'https://mcp.billing.acme.com/mcp', auth_kind: 'bearer', header_name: null, credential_hint: 'ab12', enabled: true, check_status: 'ok', check_error_code: null,
    checked_at: '2026-12-24T10:00:00Z', created_at: '2026-12-24T10:00:00Z', calls_30d: 0, failed_30d: 0, tools: [tool()], ...change };
}

interface Sent { method: string; path: string; body: unknown }

// desk stands in for the server: it keeps the lookup servers, and answer may refuse or replace one request.
function desk(servers: AILookupServer[], answer: (sent: Sent) => Response | Promise<Response> | undefined = () => undefined) {
  const state = { servers };
  const sent: Sent[] = [];
  const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const request = { method: init?.method ?? 'GET', path: url, body: init?.body ? JSON.parse(String(init.body)) : undefined };
    if (request.method !== 'GET') sent.push(request);
    const own = await answer(request);
    if (own) return own;
    if (url.startsWith('/api/v1/ai/lookup-calls')) return json({ items: [], next_before: null });
    if (request.method === 'POST' && url === '/api/v1/ai/lookup-servers') {
      state.servers = [...state.servers, lookupServer()];
      return json(lookupServer(), 201);
    }
    if (request.method === 'PATCH') return json(state.servers[0]);
    return json({ servers: state.servers, server_limit: 5, tool_limit: 10, can_store_credentials: true,
      allowed_tools: state.servers.flatMap((server) => server.tools).filter((item) => item.allowed).length });
  }));
  return { state, sent, json };
}

afterEach(() => vi.unstubAllGlobals());

function client(sandbox = false) {
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  queries.setQueryData(['me'], { workspace: { sandbox } });
  return queries;
}

function panel(permissions = ['ai_settings:read', 'ai_settings:update', 'ai_settings:manage_credentials'], { sandbox = false, value = settings() } = {}) {
  render(<QueryClientProvider client={client(sandbox)}><PermissionsContext.Provider value={permissions}>
    <LookupsPanel settings={value} timezone="UTC" onOpenAutomatic={vi.fn()} onOpenFeatures={vi.fn()} />
  </PermissionsContext.Provider></QueryClientProvider>);
}

const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }));
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

test('the Lookups tab has its own Add button, not Add provider', () => {
  desk([]);
  render(<QueryClientProvider client={client()}><AIPage isAdmin workspaceName="Northwind" timezone="UTC" shown={{ general: true, team: true, channels: true, savedReplies: true, exportData: true, billing: false, ai: true }}
    showConsent={false} settings={settings({ server: { kind: 'anthropic', label: 'Colliedesk AI', models: {} } })} onSetSlot={vi.fn()} onConsent={vi.fn()} onDismissConsent={vi.fn()} onCheck={vi.fn()}
    onAdd={vi.fn()} onListModels={vi.fn()} onSetKey={vi.fn()} onRemove={vi.fn()} onSetAutomatic={vi.fn()} onUsageMonth={vi.fn()} /></QueryClientProvider>);
  expect(screen.getByRole('button', { name: 'Add provider' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('tab', { name: 'Lookups' }));
  expect(screen.queryByRole('button', { name: 'Add provider' })).toBeNull();
});

test('a server is added in two steps; leaving the second says it has no tools yet', async () => {
  const api = desk([]);
  panel();
  fireEvent.click(await screen.findByRole('button', { name: 'Add MCP server' }));
  type('Address', 'https://mcp.billing.acme.com/mcp');
  fireEvent.blur(screen.getByLabelText('Address'));
  expect(screen.getByLabelText('Name')).toHaveValue('Billing');
  type('Access token', 'secret-token');
  press('Check and continue');
  expect(await screen.findByRole('dialog', { name: 'Choose what AI may look up' })).toBeInTheDocument();
  expect(screen.queryByDisplayValue('secret-token')).toBeNull();
  expect(api.sent[0]!.body).toEqual({ label: 'Billing', url: 'https://mcp.billing.acme.com/mcp', auth_kind: 'bearer', credential: 'secret-token' });
  press('Do this later');
  expect(await screen.findByText('AI looks nothing up here')).toBeInTheDocument();
});

test('closing while the server is checked opens no second step', async () => {
  let release: (() => void) | undefined;
  const api = desk([], (sent) => (sent.method === 'POST' ? new Promise<Response>((resolve) => { release = () => resolve(api.json(lookupServer(), 201)); }) : undefined));
  panel();
  fireEvent.click(await screen.findByRole('button', { name: 'Add MCP server' }));
  type('Address', 'https://mcp.billing.acme.com/mcp');
  type('Name', 'Billing');
  type('Access token', 'secret-token');
  press('Check and continue');
  await waitFor(() => expect(release).toBeDefined());
  press('Cancel');
  api.state.servers = [lookupServer()];
  release!();
  expect(await screen.findByText('Working')).toBeInTheDocument();
  expect(screen.queryByRole('dialog')).toBeNull();
});

async function chooseTools(server: AILookupServer, answer?: Parameters<typeof desk>[1]) {
  const api = desk([server], answer);
  panel();
  fireEvent.click(await screen.findByRole('button', { name: 'Choose tools of Billing' }));
  return { api, dialog: within(screen.getByRole('dialog', { name: 'Tools of Billing' })) };
}

test('a tool that cannot be used is not tickable, and a tool with no way to find the customer is not saved', async () => {
  const { api, dialog } = await chooseTools(lookupServer({ tools: [
    tool({ name: 'find_orders', title: 'Find orders', arguments: [{ name: 'contact', type: 'string', required: true }, { name: 'status', type: 'string', required: false }] }),
    tool({ name: 'refund', title: 'Refund', blocked_reason: 'not_read_only', read_only: false }),
  ] }));
  expect(dialog.getByRole('checkbox', { name: /^Refund/ })).toBeDisabled();
  fireEvent.click(dialog.getByRole('checkbox', { name: /^Find orders/ }));
  press('Save');
  expect(dialog.getByText('Say how this tool finds the customer.')).toBeInTheDocument();
  expect(api.sent).toEqual([]);
  fireEvent.change(dialog.getByRole('combobox', { name: 'Email field of Find orders' }), { target: { value: 'contact' } });
  press('Save');
  await waitFor(() => expect(api.sent).toHaveLength(1));
  expect(api.sent[0]!.body).toEqual({ tools: [{ name: 'find_orders', fingerprint: 'f1', customer_argument: 'contact' }], reviewed: [] });
});

test('saving as opened sends the saved choice again, and marks the changed tools shown as seen', async () => {
  const { api } = await chooseTools(lookupServer({ tools: [
    tool({ allowed: true, customer_argument: 'email' }),
    tool({ name: 'get_order', title: null, allowed: true, any_customer: true, fingerprint: 'f2', arguments: [{ name: 'order_id', type: 'number', required: true }] }),
    tool({ name: 'list_invoices', title: 'List invoices', fingerprint: 'f3', changed_at: '2026-12-24T09:00:00Z' }),
  ] }));
  press('Save');
  await waitFor(() => expect(api.sent).toHaveLength(1));
  expect(api.sent[0]!.body).toEqual({
    tools: [{ name: 'get_subscription', fingerprint: 'f1', customer_argument: 'email' }, { name: 'get_order', fingerprint: 'f2', any_customer: true }],
    reviewed: [{ name: 'list_invoices', fingerprint: 'f3' }],
  });
});

test('a tool that changed while the dialog was open is unticked and read again, the others kept', async () => {
  const before = [tool(), tool({ name: 'list_invoices', title: 'List invoices', fingerprint: 'f3' })];
  let api: ReturnType<typeof desk> | undefined;
  const made = await chooseTools(lookupServer({ tools: before }), (sent) => {
    if (sent.method !== 'PATCH') return undefined;
    api!.state.servers = [lookupServer({ tools: [before[0]!, tool({ name: 'list_invoices', title: 'List invoices', fingerprint: 'f4', description: 'Now lists cards too.' })] })];
    return api!.json({ error: { code: 'lookup_tool_changed', message: 'changed', tool: 'list_invoices' } }, 409);
  });
  api = made.api;
  fireEvent.click(made.dialog.getByRole('checkbox', { name: /^Get subscription/ }));
  fireEvent.click(made.dialog.getByRole('checkbox', { name: /^List invoices/ }));
  press('Save');
  expect(await made.dialog.findByText('List invoices changed while this was open, so nothing was saved. Read it again below, then save.')).toBeInTheDocument();
  expect(made.dialog.getByRole('checkbox', { name: /^List invoices/ })).not.toBeChecked();
  expect(made.dialog.getByRole('checkbox', { name: /^Get subscription/ })).toBeChecked();
  expect(made.dialog.getByRole('heading', { name: 'Needs a new look' })).toBeInTheDocument();
});

test('saving without ticking a changed tool clears the note on its row', async () => {
  let api: ReturnType<typeof desk> | undefined;
  api = desk([lookupServer({ tools: [tool({ changed_at: '2026-12-24T09:00:00Z' })] })], (sent) => {
    if (sent.method !== 'PATCH') return undefined;
    api!.state.servers = [lookupServer()];
    return undefined;
  });
  panel();
  expect(await screen.findByText('1 tool changed, so AI stopped using it.')).toBeInTheDocument();
  press('Review tools of Billing');
  press('Save');
  await waitFor(() => expect(screen.queryByText('1 tool changed, so AI stopped using it.')).toBeNull());
});

test('without the permissions there are no buttons to change anything', async () => {
  desk([lookupServer()]);
  panel(['ai_settings:read']);
  expect(await screen.findByText('Only admins can change AI settings.')).toBeInTheDocument();
  for (const name of ['Add MCP server', 'Choose tools of Billing', 'Actions for Billing']) expect(screen.queryByRole('button', { name })).toBeNull();
  expect(screen.queryByRole('switch')).toBeNull();
});

test('the tools dialog takes the focus, so Escape closes it and Tab never reaches the page behind', async () => {
  const { dialog } = await chooseTools(lookupServer());
  await waitFor(() => expect(dialog.getByRole('checkbox', { name: /^Get subscription/ })).toHaveFocus());
  fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
  expect(screen.queryByRole('dialog')).toBeNull();
});

const invoices = (change: Partial<AILookupTool> = {}) => tool({ name: 'list_invoices', title: 'List invoices', fingerprint: 'f3', allowed: true, customer_argument: 'email', ...change });
const subscription = (change: Partial<AILookupTool> = {}) => tool({ allowed: true, customer_argument: 'email', ...change });
const changedNow = { allowed: false, changed_at: '2026-12-24T11:00:00Z' };

// conflict refuses the first save as the server does when a tool changed, and then offers what is read again.
function conflict(named: string, read: AILookupTool[]) {
  const box: { api?: ReturnType<typeof desk>; refused: boolean } = { refused: false };
  const answer = (sent: Sent) => {
    if (sent.method !== 'PATCH' || box.refused) return undefined;
    box.refused = true;
    box.api!.state.servers = [lookupServer({ tools: read })];
    return box.api!.json({ error: { code: 'lookup_tool_changed', message: 'changed', tool: named } }, 409);
  };
  return { box, answer };
}

test.each([
  ['also changed', { ...changedNow, fingerprint: 'f4' }],
  ['is no longer read-only', { ...changedNow, fingerprint: 'f4', read_only: false, blocked_reason: 'not_read_only' as const }],
])('after a refused save, a ticked tool the server did not name that %s is unticked too', async (_name, change) => {
  const { box, answer } = conflict('get_subscription', [subscription({ ...changedNow, fingerprint: 'f2' }), invoices(change)]);
  const made = await chooseTools(lookupServer({ tools: [subscription(), invoices()] }), answer);
  box.api = made.api;
  press('Save');
  expect(await made.dialog.findByText('Get subscription and List invoices changed while this was open, so nothing was saved. Read them again below, then save.')).toBeInTheDocument();
  expect(made.dialog.getByRole('checkbox', { name: /^Get subscription/ })).not.toBeChecked();
  expect(made.dialog.getByRole('checkbox', { name: /^List invoices/ })).not.toBeChecked();
  press('Save');
  await waitFor(() => expect(made.api.sent).toHaveLength(2));
  expect((made.api.sent[1]!.body as { tools: unknown[] }).tools).toEqual([]);
});

test('a tool that changed before the first Allow is read again, and allowed with what is on the screen', async () => {
  const { box, answer } = conflict('get_subscription', [tool({ fingerprint: 'f2', description: 'Returns the plan and the card.' })]);
  box.api = desk([], answer);
  panel();
  fireEvent.click(await screen.findByRole('button', { name: 'Add MCP server' }));
  type('Address', 'https://mcp.billing.acme.com/mcp');
  type('Name', 'Billing');
  type('Access token', 'secret-token');
  press('Check and continue');
  const dialog = within(await screen.findByRole('dialog', { name: 'Choose what AI may look up' }));
  fireEvent.click(dialog.getByRole('checkbox', { name: /^Get subscription/ }));
  press('Allow 1 tool');
  expect(await dialog.findByText('Get subscription changed while this was open, so nothing was saved. Read it again below, then save.')).toBeInTheDocument();
  expect(dialog.getByText('Returns the plan and the card.')).toBeInTheDocument();
  const box2 = dialog.getByRole('checkbox', { name: /^Get subscription/ });
  expect(box2).not.toBeChecked();
  await waitFor(() => expect(box2).toHaveFocus());
  fireEvent.click(box2);
  press('Allow 1 tool');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect((box.api!.sent.at(-1)!.body as { tools: Array<{ fingerprint: string }> }).tools[0]!.fingerprint).toBe('f2');
});

const many = () => Array.from({ length: 9 }, (_, n) => tool({ name: `tool_${n}`, title: `Tool ${n}`, description: 'Reads.' }));

test('searching never hides a changed tool that saving marks as seen, and Enter in the search box saves nothing', async () => {
  const { dialog } = await chooseTools(lookupServer({ tools: [...many(), tool({ name: 'aa_changed', title: 'Changed tool', changed_at: '2026-12-24T09:00:00Z' })] }));
  const search = dialog.getByRole('searchbox', { name: 'Search tools' });
  fireEvent.change(search, { target: { value: 'Tool 7' } });
  expect(dialog.queryByRole('checkbox', { name: /^Tool 6/ })).toBeNull();
  expect(dialog.getByRole('checkbox', { name: /^Changed tool/ })).toBeInTheDocument();
  expect(fireEvent.keyDown(search, { key: 'Enter' })).toBe(false);
});

test.each([
  ['changed and could answer about anyone before', { changed_at: '2026-12-24T09:00:00Z', any_customer: true }],
  ['has two fields that could take the email', { arguments: [{ name: 'email', type: 'string', required: true }, { name: 'customer_email', type: 'string', required: false }] }],
  ['has one field that is not plainly the email', { arguments: [{ name: 'contact', type: 'string', required: true }] }],
])('nothing is picked for a tool that %s', async (_name, change) => {
  const { dialog } = await chooseTools(lookupServer({ tools: [tool(change)] }));
  fireEvent.click(dialog.getByRole('checkbox', { name: /^Get subscription/ }));
  for (const radio of dialog.getAllByRole('radio')) expect(radio).not.toBeChecked();
});

test('choosing that a tool may answer about anyone says what follows', async () => {
  const { dialog } = await chooseTools(lookupServer());
  fireEvent.click(dialog.getByRole('checkbox', { name: /^Get subscription/ }));
  expect(dialog.queryByText(/another customer’s order number or ID/)).toBeNull();
  fireEvent.click(dialog.getByRole('radio', { name: /^Another way/ }));
  expect(dialog.getByText(/another customer’s order number or ID/)).toBeInTheDocument();
});

test('at the workspace limit no further tool can be ticked', async () => {
  const taken = Array.from({ length: 10 }, (_, n) => tool({ name: `t${n}`, title: `Taken ${n}`, allowed: true, customer_argument: 'email' }));
  const api = desk([lookupServer({ tools: [...taken, tool()] })]);
  panel();
  fireEvent.click(await screen.findByRole('button', { name: 'Choose tools of Billing' }));
  const dialog = within(screen.getByRole('dialog', { name: 'Tools of Billing' }));
  expect(dialog.getByRole('checkbox', { name: /^Get subscription/ })).toBeDisabled();
  expect(dialog.getByText('10 of 10 tools allowed in this workspace. Untick one to pick another.')).toBeInTheDocument();
  expect(api.sent).toEqual([]);
});

test('a sandbox asks the server for no lookups', () => {
  desk([lookupServer()]);
  panel(undefined, { sandbox: true });
  expect(screen.getByText('Lookups do not run in a sandbox')).toBeInTheDocument();
  expect(vi.mocked(fetch)).not.toHaveBeenCalled();
});

test('a daily limit of 0 is said above the servers', async () => {
  desk([lookupServer()]);
  panel(undefined, { value: settings({ automatic: { ...settings().automatic, lookup_per_day: 0 } }) });
  expect(await screen.findByText('Lookups are off: the daily limit is 0.')).toBeInTheDocument();
});

test('without the permission for keys there is no way to add a server', async () => {
  desk([lookupServer()]);
  panel(['ai_settings:read', 'ai_settings:update']);
  expect(await screen.findByRole('button', { name: 'Choose tools of Billing' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Add MCP server' })).toBeNull();
});
